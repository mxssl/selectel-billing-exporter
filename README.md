# Selectel Billing Exporter

[![CI](https://github.com/mxssl/selectel-billing-exporter/actions/workflows/ci.yaml/badge.svg)](https://github.com/mxssl/selectel-billing-exporter/actions/workflows/ci.yaml)
[![Release](https://img.shields.io/github/v/release/mxssl/selectel-billing-exporter)](https://github.com/mxssl/selectel-billing-exporter/releases/latest)

Prometheus exporter для получения информации по биллингу аккаунта облака [Selectel](https://selectel.ru).

## Как работает экспортер

Экспортер при старте и затем раз в час запрашивает `https://api.selectel.ru/v3/balances`
с API-токеном, получает баланс счета в формате JSON и отдает его по url `/metrics`
в формате Prometheus.

При ошибке API экспортер сохраняет последние полученные значения и повторяет запрос через час.

Для работы экспортера нужно получить API [токен](https://my.selectel.ru/profile/apikeys).

## Метрики

| Метрика                      | Описание                                  |
| ---------------------------- | ----------------------------------------- |
| `selectel_billing_final_sum` | Баланс счета в копейках                   |
| `selectel_billing_debt_sum`  | Сумма задолженности в копейках            |

Также отдаются стандартные метрики Go-рантайма и процесса (`go_*`, `process_*`).

## Настройка

| Переменная окружения | Обязательная | По умолчанию | Описание                         |
| -------------------- | ------------ | ------------ | -------------------------------- |
| `TOKEN`              | да           | —            | API-токен Selectel               |
| `LISTEN_ADDR`        | нет          | `0.0.0.0:80` | Адрес, на котором слушает HTTP-сервер |

## Как запустить

Текущий релиз: [1.2.0](https://github.com/mxssl/selectel-billing-exporter/releases/tag/1.2.0).
Docker-образ и готовый бинарный файл предназначены для Linux amd64.

Docker-образ собран на базе [distroless](https://github.com/GoogleContainerTools/distroless)
(`gcr.io/distroless/static-debian13:nonroot`): в нем нет shell и пакетного менеджера,
а процесс запускается от непривилегированного пользователя `nonroot` (UID 65532).

### Установка бинарного файла

```sh
curl -fLO https://github.com/mxssl/selectel-billing-exporter/releases/download/1.2.0/selectel-billing-exporter-linux-amd64.tar.gz
curl -fLO https://github.com/mxssl/selectel-billing-exporter/releases/download/1.2.0/checksums.txt
sha256sum --ignore-missing -c checksums.txt
tar -xzf selectel-billing-exporter-linux-amd64.tar.gz
sudo install -m 0755 selectel-billing-exporter /usr/local/bin/selectel-billing-exporter
```

Задайте непустой `TOKEN` и запустите экспортер. Чтобы не требовались права на порт 80,
укажите непривилегированный порт:

```sh
TOKEN='<ваш_Selectel_API_токен>' LISTEN_ADDR=':9100' selectel-billing-exporter
```

Метрики будут доступны по адресу `http://localhost:9100/metrics`.

### Запуск с помощью Docker Compose

Создаем `compose.yaml` файл:

```yaml
services:
  selectel_exporter:
    image: mxssl/selectel-billing-exporter:1.2.0
    ports:
      - "6789:80"
    restart: always
    read_only: true
    security_opt:
      - no-new-privileges:true
    environment:
      TOKEN: ${TOKEN:?Укажите Selectel API токен}
```

Запускаем экспортер:

```sh
export TOKEN='<ваш_Selectel_API_токен>'
docker compose pull
docker compose up -d
```

Проверить работу экспортера:

```sh
docker compose ps
docker compose logs
```

Метрики доступны по url `your_ip:6789/metrics`.

Для обновления существующей установки укажите тег `1.2.0` в `compose.yaml`
и повторите `docker compose pull && docker compose up -d`.

## Kubernetes

### Helm

[Установка helm чарта](https://github.com/mxssl/helm-charts/tree/main/charts/selectel-billing-exporter)

### Создание манифестов вручную

Не все среды выполнения разрешают непривилегированному пользователю слушать порт 80,
поэтому в примере экспортер слушает порт 8080.

```yaml
---
apiVersion: v1
kind: Secret
metadata:
  name: selectel-billing
  namespace: exporters
stringData:
  token: <YOUR-TOKEN>

---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: selectel-billing
  namespace: exporters
spec:
  selector:
    matchLabels:
      component: selectel-billing
  template:
    metadata:
      labels:
        component: selectel-billing
    spec:
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: exporter
          image: mxssl/selectel-billing-exporter:1.2.0
          ports:
            - name: metrics
              containerPort: 8080
          env:
            - name: LISTEN_ADDR
              value: ":8080"
            - name: TOKEN
              valueFrom:
                secretKeyRef:
                  name: selectel-billing
                  key: token
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]

---
apiVersion: v1
kind: Service
metadata:
  name: selectel-billing
  namespace: exporters
spec:
  ports:
    - name: exporter
      port: 6789
      targetPort: metrics
  selector:
    component: selectel-billing
```

```sh
kubectl create namespace exporters --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -n exporters -f your-file.yaml
kubectl rollout status -n exporters deployment/selectel-billing
```

Внутри кластера метрики будут доступны по адресу `selectel-billing.exporters.svc.cluster.local:6789/metrics`.

## Настройка для Prometheus

```yaml
- job_name: "selectel_billing"
  scrape_interval: 60m
  static_configs:
    - targets: ["exporter_address:6789"]
```

## Пример алерта для Alertmanager

```yaml
- alert: selectel_billing
  expr: selectel_billing_final_sum{job="selectel_billing"} / 100 < 30000
  for: 180s
  labels:
    severity: warning
  annotations:
    summary: "{{ $labels.instance }}: В хостинге Selectel на счете меньше 30 000 рублей"
    description: "Необходимо пополнить счет в хостинге Selectel"
```

## Дашборд для Grafana

[Дашборд](https://grafana.com/dashboards/9315)

## Разработка

Требуется Go 1.27+.

```sh
make test   # тесты с race detector
make lint   # golangci-lint
make build  # сборка бинарного файла
docker build -t selectel-billing-exporter .
```

## Обновление с версий 1.1.x

- Docker-образ переведен с Alpine на distroless: внутри больше нет shell, `apk`,
  `wget` и `curl`, а процесс работает от пользователя `nonroot`. Healthcheck'и
  и команды вида `sh -c ...` внутри контейнера больше не сработают.
- Пользователь `nonroot` может слушать порт 80 только если среда выполнения
  разрешает непривилегированные порты (`net.ipv4.ip_unprivileged_port_start=0`).
  Docker в сетевом режиме bridge делает это по умолчанию, а при `network_mode: host`,
  `hostNetwork: true` в Kubernetes и в некоторых container runtime экспортер
  завершится с ошибкой `bind: permission denied`. В этих случаях задайте
  `LISTEN_ADDR` с портом выше 1024 (например `:8080`) или установите для пода
  sysctl `net.ipv4.ip_unprivileged_port_start=0`.
- Точка входа образа — `/app` (`ENTRYPOINT`). Старое переопределение
  `command: ["./app"]` продолжает работать.
- Добавлена переменная `LISTEN_ADDR` для смены адреса и порта.
- `/metrics` отвечает только на `GET` и `HEAD`.
