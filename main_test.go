package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testToken = "test-token"

// newTestClient returns a billingClient that talks to a local test server.
func newTestClient(t *testing.T, handler http.HandlerFunc) *billingClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &billingClient{url: srv.URL, token: testToken, httpClient: srv.Client()}
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestFetch(t *testing.T) {
	testdata, err := os.ReadFile("testdata/SelectelBillingRespExample.json")
	require.NoError(t, err)

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, testToken, r.Header.Get("X-Token"))
		_, _ = w.Write(testdata)
	})

	got, err := client.fetch(t.Context())
	require.NoError(t, err)
	assert.Equal(t, billing{FinalSum: 33218108, DebtSum: 0}, got)
}

func TestFetchErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":"unauthorized"}`},
		{"server error", http.StatusServiceUnavailable, `unavailable`},
		{"invalid JSON", http.StatusOK, `{`},
		{"empty billing", http.StatusOK, `{"data":{"billings":[]}}`},
		{"missing data", http.StatusOK, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, respond(tc.status, tc.body))
			_, err := client.fetch(t.Context())
			assert.Error(t, err)
		})
	}
}

func TestFetchCancellation(t *testing.T) {
	client := newTestClient(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := client.fetch(ctx)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestRecordMetricsWaitsAfterFailure(t *testing.T) {
	called := make(chan struct{}, 10)
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		called <- struct{}{}
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { recordMetrics(ctx, client, newGauges(), time.Hour); close(done) }()

	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("initial request was not made")
	}
	select {
	case <-called:
		t.Error("retried without waiting")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("poller did not stop")
	}
}

func TestRecordMetricsPreservesBalanceAfterFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var calls atomic.Int32
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"data":{"billings":[{"final_sum":12345,"debt_sum":67}]}}`))
			return
		}
		cancel()
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	g := newGauges()
	done := make(chan struct{})
	go func() { recordMetrics(ctx, client, g, 10*time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("poller did not stop")
	}

	assert.GreaterOrEqual(t, calls.Load(), int32(2))
	assert.InDelta(t, 12345, testutil.ToFloat64(g.finalSum), 0)
	assert.InDelta(t, 67, testutil.ToFloat64(g.debtSum), 0)
}

func TestGaugesRegister(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()
	g := newGauges()
	g.register(reg)
	g.set(billing{FinalSum: 1, DebtSum: 2})

	count, err := testutil.GatherAndCount(reg, "selectel_billing_final_sum", "selectel_billing_debt_sum")
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}
