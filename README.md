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
| `LISTEN_ADDR`        | нет          | `0.0.0.0:8080` | Адрес, на котором слушает HTTP-сервер |

## Как запустить

Текущий релиз: [1.3.0](https://github.com/mxssl/selectel-billing-exporter/releases/tag/1.3.0).
Docker-образ и готовый бинарный файл предназначены для Linux amd64.

Docker-образ собран на базе [distroless](https://github.com/GoogleContainerTools/distroless)
(`gcr.io/distroless/static-debian13:nonroot`): в нем нет shell и пакетного менеджера,
а процесс запускается от непривилегированного пользователя `nonroot` (UID 65532).

### Установка бинарного файла

```sh
curl -fLO https://github.com/mxssl/selectel-billing-exporter/releases/download/1.3.0/selectel-billing-exporter-linux-amd64.tar.gz
curl -fLO https://github.com/mxssl/selectel-billing-exporter/releases/download/1.3.0/checksums.txt
sha256sum --ignore-missing -c checksums.txt
tar -xzf selectel-billing-exporter-linux-amd64.tar.gz
sudo install -m 0755 selectel-billing-exporter /usr/local/bin/selectel-billing-exporter
```

Задайте непустой `TOKEN` и запустите экспортер:

```sh
TOKEN='<ваш_Selectel_API_токен>' selectel-billing-exporter
```

Метрики будут доступны по адресу `http://localhost:8080/metrics`.
Порт можно изменить переменной `LISTEN_ADDR`, например `LISTEN_ADDR=':9100'`.

### Запуск с помощью Docker Compose

Создаем `compose.yaml` файл:

```yaml
services:
  selectel_exporter:
    image: mxssl/selectel-billing-exporter:1.3.0
    ports:
      - "6789:8080"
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

Для обновления существующей установки укажите тег `1.3.0` в `compose.yaml`
и повторите `docker compose pull && docker compose up -d`.

## Kubernetes

### Helm

Чарт версии `1.1.0` устанавливает экспортер `1.3.0`:

```sh
helm repo add mxssl https://mxssl.github.io/helm-charts
helm repo update

helm upgrade \
  --install selectel-billing-exporter \
  --create-namespace \
  --namespace selectel-billing-exporter \
  --set token='<ваш_Selectel_API_токен>' \
  --version 1.1.0 \
  mxssl/selectel-billing-exporter
```

Чтобы не передавать токен через values, создайте Secret заранее и укажите его имя:

```sh
kubectl -n selectel-billing-exporter create secret generic selectel-token \
  --from-literal=token='<ваш_Selectel_API_токен>'

helm upgrade --install selectel-billing-exporter mxssl/selectel-billing-exporter \
  --namespace selectel-billing-exporter \
  --version 1.1.0 \
  --set existingSecret.name=selectel-token
```

По умолчанию чарт создает `ServiceMonitor`, поэтому в кластере должны быть установлены
CRD Prometheus Operator. Если их нет, добавьте `--set metrics.enabled=false`.
Внутри кластера метрики доступны по адресу
`selectel-billing-exporter.selectel-billing-exporter.svc:80/metrics`.

Все параметры чарта описаны в его
[README](https://github.com/mxssl/helm-charts/tree/main/charts/selectel-billing-exporter).

### Создание манифестов вручную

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
          image: mxssl/selectel-billing-exporter:1.3.0
          ports:
            - name: metrics
              containerPort: 8080
          env:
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

## Обновление с версии 1.2.x

- Порт по умолчанию изменен с `80` на `8080`, поэтому экспортеру больше не нужны
  права на привилегированный порт. Обновите проброс портов (`6789:80` → `6789:8080`),
  `containerPort`/`targetPort` в Kubernetes и адреса в конфигурации Prometheus,
  если они указывают на порт контейнера напрямую. Чтобы сохранить старое поведение,
  задайте `LISTEN_ADDR=0.0.0.0:80`.
- Пользователям helm нужно обновить чарт до версии `1.1.0`: старые версии чарта
  ожидают порт 80. В чарте `1.1.0` токен хранится в Secret, а установка без
  `token` или `existingSecret.name` завершается ошибкой.

## Обновление с версий 1.1.x

Помимо изменений из раздела выше:

- Docker-образ переведен с Alpine на distroless: внутри больше нет shell, `apk`,
  `wget` и `curl`, а процесс работает от пользователя `nonroot`. Healthcheck'и
  и команды вида `sh -c ...` внутри контейнера больше не сработают.
- Если задать `LISTEN_ADDR` с портом ниже 1024 (например `:80`), пользователь `nonroot`
  сможет его слушать только если среда выполнения разрешает это
  (`net.ipv4.ip_unprivileged_port_start=0`). Docker в режиме bridge делает это
  по умолчанию, а при `network_mode: host`, `hostNetwork: true` и в некоторых
  container runtime экспортер завершится с ошибкой `bind: permission denied`.
- Точка входа образа — `/app` (`ENTRYPOINT`). Старое переопределение
  `command: ["./app"]` продолжает работать.
- Добавлена переменная `LISTEN_ADDR` для смены адреса и порта.
- `/metrics` отвечает только на `GET` и `HEAD`.
