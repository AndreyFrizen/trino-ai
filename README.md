# Trino + AI: локальный стенд на Kubernetes (Kind) + Ollama

Практический стенд для изучения того, как AI-функции работают внутри Trino. 
Стек: **Kind** (Kubernetes-in-Docker) → **Helm-чарт** `trinodb/trino` → **Trino 484** (coordinator + worker) → **Ollama** (локальный LLM `qwen2.5-coder:1.5b`).

Все данные и инференс остаются на локальной машине — ни один запрос не уходит в облако.

---

## 1. Суть: что такое AI в Trino

Trino — это не база данных, а **federated query engine**: SQL-движок, который подключается к разным источникам через **каталоги** (connectors). Каждый каталог = именованное подключение.

AI-функции в Trino реализованы как **особый каталог с коннектором `ai`**. В отличие от postgres/mysql-каталогов, он предоставляет не таблицы, а **скалярные SQL-функции**, которые под капотом делают HTTP-вызов к внешнему LLM.

```
SELECT llm.ai.ai_gen('Назови 3 факта о Trino');
       └──┬──┘ └┬┘ └──┬───┘
     catalog schema function
```

Поддерживаемые провайдеры: **OpenAI**, **Anthropic**, **Ollama** (через OpenAI-compatible API). LLM всегда работает **вне** Trino — Trino только оркестрирует вызовы.

### 7 встроенных функций

| Функция | Сигнатура | Что делает |
|---------|-----------|-----------|
| `ai_gen` | `(prompt) → varchar` | Генерация текста |
| `ai_analyze_sentiment` | `(text) → varchar` | `positive` / `negative` / `neutral` / `mixed` |
| `ai_classify` | `(text, labels) → varchar` | Классификация по меткам |
| `ai_extract` | `(text, labels) → map` | Извлечение сущностей |
| `ai_fix_grammar` | `(text) → varchar` | Исправление грамматики |
| `ai_mask` | `(text, labels) → varchar` | Маскирование PII → `[MASKED]` |
| `ai_translate` | `(text, lang) → varchar` | Перевод |

---

## 2. Архитектура стенда

```
┌──────────────────────────────────────────────────────────────┐
│  Trino CLI / DBeaver / Web UI (http://localhost:8080)        │
└──────────────────────────┬───────────────────────────────────┘
                           │ Trino client protocol (HTTP)
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Coordinator (pod)                                           │
│  - парсит SQL, строит план                                   │
│  - AI-функция → TableScan[ai | ai_gen]                       │
│  - раздаёт splits worker'ам                                  │
└──────────────────────────┬───────────────────────────────────┘
                           │ Trino internal protocol
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Worker (pod)                                                │
│  - получает split с промптом                                 │
│  - HTTP POST → http://172.18.0.1:11434/v1/chat/completions   │
│    (OpenAI-compatible формат)                                │
└──────────────────────────┬───────────────────────────────────┘
                           │ HTTP (docker bridge network)
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Ollama (на хосте, 0.0.0.0:11434)                            │
│  - модель qwen2.5-coder:1.5b                                 │
│  - инференс на CPU, данные не покидают машину                │
└──────────────────────────────────────────────────────────────┘
```

**Ключевая идея:** worker — обычный Java-процесс, который делает HTTP POST в формате OpenAI. Никакой магии. Именно поэтому можно подставить любой OpenAI-совместимый эндпоинт.

---

## 3. Быстрый старт

### 3.1. Требования

- Docker (или Podman с совместимостью)
- `kind`, `kubectl`, `helm`
- Java 11+ (для Trino CLI)
- 8+ GB RAM для Docker
- `curl`, `jq`

### 3.2. Ollama

```bash
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen2.5-coder:1.5b
```

**Важно:** по умолчанию Ollama слушает только `127.0.0.1`. Kind-нода (Docker-контейнер) до него не достучится. Разрешаем все интерфейсы:

```bash
sudo mkdir -p /etc/systemd/system/ollama.service.d
sudo tee /etc/systemd/system/ollama.service.d/override.conf <<'EOF'
[Service]
Environment="OLLAMA_HOST=0.0.0.0:11434"
EOF
sudo systemctl daemon-reload
sudo systemctl restart ollama

# Проверка
ss -tlnp | grep 11434   # должно быть 0.0.0.0:11434
```

### 3.3. Kind-кластер

```bash
kind create cluster --name trino-demo
kubectl config use-context kind-trino-demo
```

### 3.4. Namespace и Secret

```bash
kubectl create namespace trino-demo
kubectl create secret generic trino-ai-secret \
  -n trino-demo \
  --from-literal=gemini-api-key="YOUR_KEY_IF_USING_GEMINI"
```

### 3.5. Зеркала Docker Hub (если образ не тянется)

```bash
sudo tee /etc/docker/daemon.json <<'EOF'
{
  "exec-opts": ["native.cgroupdriver=systemd"],
  "registry-mirrors": [
    "https://mirror.gcr.io",
    "https://dockerhub.timeweb.cloud"
  ]
}
EOF
sudo systemctl daemon-reload
sudo systemctl restart docker
```

### 3.6. Helm-чарт и values.yaml

```bash
helm repo add trino https://trinodb.github.io/charts/
helm repo update
```

`trino-values.yaml`:

```yaml
server:
  workers: 1
  config:
    properties:
      query.max-memory: 2GB
      query.max-memory-per-node: 1GB
      sql.path: llm.ai

coordinator:
  jvm:
    maxHeapSize: 2G
  resources:
    requests: { cpu: 500m, memory: 1Gi }
    limits:   { cpu: "1",  memory: 2Gi }

worker:
  jvm:
    maxHeapSize: 2G
  resources:
    requests: { cpu: 500m, memory: 1Gi }
    limits:   { cpu: "1",  memory: 2Gi }

catalogs:
  tpch: |
    connector.name=tpch
    tpch.splits-per-node=4
  llm: |
    connector.name=ai
    ai.provider=openai
    ai.model=qwen2.5-coder:1.5b
    ai.openai.endpoint=http://172.18.0.1:11434
    ai.openai.api-key=ollama

image:
  tag: "484"
  pullPolicy: IfNotPresent

service:
  type: ClusterIP
  port: 8080
```

> **Про `172.18.0.1`:** это IP docker-bridge шлюза, доступный изнутри Kind-нод. Узнать свой: `docker exec trino-demo-control-plane ip route | grep default`. На Linux **`host.docker.internal` не работает** — это фича Docker Desktop для Mac/Windows.

### 3.7. Деплой

```bash
helm install my-trino trino/trino -n trino-demo -f trino-values.yaml
kubectl get pods -n trino-demo -w   # ждём 1/1 Running
```

### 3.8. Подключение

```bash
kubectl port-forward -n trino-demo svc/my-trino-trino 8080:8080
```

В другом терминале:

```bash
curl -L https://repo1.maven.org/maven2/io/trino/trino-cli/476/trino-cli-476-executable.jar \
  -o /tmp/trino
chmod +x /tmp/trino
/tmp/trino --server http://localhost:8080
```

Или через браузер: `http://localhost:8080` — веб-консоль с дашбордом и Query details.

---

## 4. Проверка и примеры

### 4.1. Базовая проверка

```sql
SHOW CATALOGS;
-- llm, system, tpcds, tpch

SHOW FUNCTIONS FROM llm.ai;
-- 7 функций
```

### 4.2. AI-функции

```sql
-- Генерация
SELECT llm.ai.ai_gen('Назови 3 факта о Trino');

-- Тональность
SELECT llm.ai.ai_analyze_sentiment('I love Trino');

-- Классификация
SELECT llm.ai.ai_classify('Buy now!', ARRAY['spam', 'not spam']);

-- Извлечение сущностей
SELECT llm.ai.ai_extract('John is 25 years old', ARRAY['name', 'age']);

-- Маскирование PII
SELECT llm.ai.ai_mask(
    'Contact me at 555-1234 or visit 123 Main St.',
    ARRAY['phone', 'address']
);

-- Перевод
SELECT llm.ai.ai_translate('I like coffee', 'ru');
```

### 4.3. Обогащение данных из tpch

```sql
SELECT
    o_comment,
    llm.ai.ai_analyze_sentiment(o_comment) AS sentiment,
    llm.ai.ai_translate(o_comment, 'ru')   AS translation
FROM tpch.tiny.orders
WHERE o_comment IS NOT NULL AND o_comment <> ''
LIMIT 5;
```

### 4.4. Материализация результата

```sql
CREATE TABLE tpch.tiny.analyzed_orders AS
SELECT
    o_orderkey,
    o_comment,
    llm.ai.ai_analyze_sentiment(o_comment) AS sentiment
FROM tpch.tiny.orders
WHERE o_comment IS NOT NULL
LIMIT 10;
```

### 4.5. План запроса — AI как TableScan

```sql
EXPLAIN SELECT llm.ai.ai_gen('Привет');
```

В выводе ищем `TableScan[ai | ai_gen]`. Trino представляет вызов LLM как сканирование виртуальной таблицы — поэтому функции работают в `WHERE`, `JOIN`, `CTE`, `INSERT INTO ... SELECT`.

---

## 5. Что посмотреть «изнутри»

### 5.1. Конфиги внутри пода

```bash
kubectl exec -n trino-demo deployment/my-trino-trino-coordinator -- ls /etc/trino/catalog/
kubectl exec -n trino-demo deployment/my-trino-trino-coordinator -- cat /etc/trino/catalog/llm.properties
kubectl exec -n trino-demo deployment/my-trino-trino-coordinator -- cat /etc/trino/config.properties
```

### 5.2. Логи worker'а — реальный HTTP-вызов к LLM

```bash
kubectl logs -n trino-demo -f deployment/my-trino-trino-worker | grep -iE "http|11434|qwen|token"
```

### 5.3. Логи Ollama — входящий запрос

```bash
journalctl -u ollama -f --since "5 minutes ago"
```

### 5.4. System-каталог — метаданные кластера

```sql
SELECT * FROM system.runtime.nodes;
SELECT query_id, state, query FROM system.runtime.queries WHERE state = 'RUNNING';
```

### 5.5. Проверка сети из Kind-ноды до хоста

```bash
kubectl exec -n trino-demo deployment/my-trino-trino-worker -- \
  curl -s http://172.18.0.1:11434/api/tags | head -c 200
```

---

## 6. Плюсы и минусы AI в Trino

### ✅ Норм (что хорошо)

| Плюс | Пояснение |
|------|-----------|
| **SQL-first** | Не нужен Python/R — аналитик работает в привычном SQL |
| **7 функций из коробки** | Sentiment, classify, extract, grammar, gen, mask, translate |
| **Мультипровайдерность** | OpenAI, Anthropic, Ollama (Llama, DeepSeek, Phi, Mistral, Gemma, Qwen) |
| **Разные модели на разные функции** | Дорогая модель — только для генерации, дешёвая — для классификации |
| **Несколько catalog'ов** | Можно подключить несколько LLM-провайдеров одновременно |
| **PII-маскирование в запросе** | `ai_mask()` для GDPR без отдельного ETL |
| **Локальный запуск через Ollama** | Данные не покидают инфраструктуру — критично для regulated |
| **Интеграция в пайплайны** | Работает внутри `CREATE TABLE AS SELECT`, `INSERT INTO`, CTE, JOIN |
| **Минимальная конфигурация** | Один properties-файл + перезапуск |
| **Federated** | JOIN с обычными каталогами (postgres, hive, iceberg) в одном запросе |

### ❌ Не норм (ограничения)

| Минус | Пояснение |
|-------|-----------|
| **Нет AWS Bedrock / Azure OpenAI** | Только OpenAI-compatible API, Anthropic, Ollama |
| **LLM — внешний сервис** | Trino не хостит модель, нужен отдельный endpoint |
| **Стоимость линейна от строк** | 10M строк = 10M HTTP-запросов к API |
| **Нет батчинга и кэширования** | Один вызов на каждую строку, нет «пакетного» API |
| **Latency** | Сетевой round-trip к LLM на каждую строку — плохо для дашбордов |
| **Только текст** | Нет изображений, аудио, табличных предсказаний |
| **Не distributed-оптимизировано** | Как и ML-функции, не распараллеливается эффективно |
| **Приватность в облаке** | Cloud-провайдеры (OpenAI/Anthropic) получают данные |
| **Нет fine-tuning / RAG** | Системный промпт зашит в функцию, кастомизация ограничена |
| **Относительно свежая фича** | Появилась в Trino 471 (февраль 2025), API может меняться |
| **Gemini через OpenAI-compat капризен** | Требует `?key=` в URL, а не `Authorization: Bearer` — нужен прокси (LiteLLM) или Ollama |
