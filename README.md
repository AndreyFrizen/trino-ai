**Docs** - **https://trino.io/docs/current/functions/ai.html**

```
SELECT llm.ai.ai_gen('Trino');
       └──┬──┘ └┬┘ └──┬───┘
     catalog schema function
```

LLM всегда работает **вне** Trino — Trino только оркестрирует вызовы.

### Встроенные функций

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

### 3.2. Ollama

```bash
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen2.5-coder:1.5b
```

[Service]
Environment="OLLAMA_HOST=0.0.0.0:11434"

### 3.3. Kind-кластер

```bash
kind create cluster --name trino-ai
kubectl config use-context kind-trino-ai
```

### 3.4. Namespace

```bash
kubectl create namespace trino-demo
```

### 3.7. Деплой

```bash
helm install my-trino trino/trino -n trino-demo -f trino-values.yaml
kubectl get pods -n trino-demo -w   # ждём 1/1 Running
```

### 3.8. Подключение

```bash
kubectl port-forward -n trino-demo svc/my-trino-trino 8080:8080
```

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
SELECT llm.ai.ai_translate('I like trino', 'ru');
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
