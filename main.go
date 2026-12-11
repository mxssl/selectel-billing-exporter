package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	defaultAPIURL     = "https://api.selectel.ru/v3/balances"
	defaultListenAddr = "0.0.0.0:80"
	pollInterval      = time.Hour
	requestTimeout    = 15 * time.Second
	shutdownTimeout   = 5 * time.Second
)

type billing struct {
	FinalSum int `json:"final_sum"`
	DebtSum  int `json:"debt_sum"`
}

type selectelBillingResponse struct {
	Data struct {
		Billings []billing `json:"billings"`
	} `json:"data"`
}

// billingClient запрашивает баланс аккаунта в Selectel API.
type billingClient struct {
	url        string
	token      string
	httpClient *http.Client
}

func newBillingClient(token string) *billingClient {
	return &billingClient{
		url:        defaultAPIURL,
		token:      token,
		httpClient: &http.Client{Timeout: requestTimeout},
	}
}

type gauges struct {
	finalSum prometheus.Gauge
	debtSum  prometheus.Gauge
}

func newGauges() gauges {
	return gauges{
		finalSum: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "selectel_billing_final_sum",
			Help: "selectel billing final sum",
		}),
		debtSum: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "selectel_billing_debt_sum",
			Help: "selectel billing debt sum",
		}),
	}
}

func (g gauges) register(reg prometheus.Registerer) {
	reg.MustRegister(g.finalSum, g.debtSum)
}

func (g gauges) set(b billing) {
	g.finalSum.Set(float64(b.FinalSum))
	g.debtSum.Set(float64(b.DebtSum))
}

func main() {
	log.Println("Selectel Billing Exporter запущен")

	token := strings.TrimSpace(os.Getenv("TOKEN"))
	if token == "" {
		log.Fatal("Переменная окружения TOKEN, которая должна содержать Selectel API ключ, не установлена")
	}
	listenAddr := cmp.Or(strings.TrimSpace(os.Getenv("LISTEN_ADDR")), defaultListenAddr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	g := newGauges()
	g.register(prometheus.DefaultRegisterer)
	go recordMetrics(ctx, newBillingClient(token), g, pollInterval)

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: requestTimeout,
		ReadTimeout:       requestTimeout,
		WriteTimeout:      requestTimeout,
		IdleTimeout:       time.Minute,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Ошибка HTTP-сервера: %v", err)
		}
	}()

	log.Printf("Экспортер готов принимать запросы от Prometheus на %s/metrics", listenAddr)

	<-ctx.Done()

	log.Println("Изящно завершаем работу экспортера...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatal(err)
	}
}

// recordMetrics опрашивает API сразу и затем с заданным интервалом.
// При ошибке сохраняются последние успешно полученные значения.
func recordMetrics(ctx context.Context, client *billingClient, g gauges, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if b, err := client.fetch(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("Не удалось получить ответ от Selectel API: %v", err)
		} else {
			g.set(b)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// fetch возвращает баланс первого биллинг-аккаунта.
func (c *billingClient) fetch(ctx context.Context) (billing, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return billing{}, err
	}
	req.Header.Set("X-Token", c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return billing{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return billing{}, fmt.Errorf("selectel API returned HTTP %d", resp.StatusCode)
	}

	var response selectelBillingResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return billing{}, fmt.Errorf("decode Selectel billing response: %w", err)
	}
	if len(response.Data.Billings) == 0 {
		return billing{}, errors.New("selectel API returned no billing accounts")
	}
	return response.Data.Billings[0], nil
}
