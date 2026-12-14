## 1 Docs - https://trino.io/docs/current/functions/ai.html

> **Версии и зависимости:** [versions.md](./versions.md)

```
SELECT llm.ai.ai_gen('Trino');
       └──┬──┘ └┬┘ └──┬───┘
     catalog schema function
```

LLM всегда работает **вне** Trino — Trino только оркестрирует вызовы.

### Internal Func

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

## 2 Stand

```
┌──────────────────────────────────────────────────────────────┐
│  Trino CLI / DBeaver / Web UI (http://localhost:8080)        │
└──────────────────────────┬───────────────────────────────────┘
                           │ HTTP
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Coordinator                                                 │
│  - парсит SQL, строит план                                   │
│  - AI-функция → TableScan[ai | ai_gen]                       │
│  - раздаёт splits worker'ам                                  │
└──────────────────────────┬───────────────────────────────────┘
                           │ Trino internal protocol
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Worker                                                      │
│  - получает split с промптом                                 │
│  - HTTP POST → http://172.18.0.1:11434/v1/chat/completions   │
└──────────────────────────┬───────────────────────────────────┘
                           │ HTTP 
                           ▼
┌──────────────────────────────────────────────────────────────┐
│  Ollama                                                      │
│  - модель qwen2.5-coder:1.5b                                 │
└──────────────────────────────────────────────────────────────┘
```

---

### 3.1 Ollama

```bash
    curl -fsSL https://ollama.com/install.sh | sh
    ollama pull qwen2.5-coder:1.5b
```

### 3.2 Kind-cluster

```bash
    kind create cluster --name trino-ai
    kubectl config use-context kind-trino-ai
```

### 3.3 Namespace

```bash
    kubectl create namespace trino-ai
```

### 3.4 Deploy

```bash
    helm install my-trino trino/trino -n trino-ai -f trino-values.yaml
    kubectl get pods -n trino-demo
```

### 3.5 Port Forward

```bash
    kubectl port-forward -n trino-demo svc/my-trino-trino 8080:8080
```

Выбрасывается на http://localhost:8080

---

## 4 Example

### 4.1 Basic

```sql
SHOW CATALOGS;

SHOW FUNCTIONS FROM llm.ai;
```

### 4.2 AI-функции

```sql
-- Generation
SELECT llm.ai.ai_gen('Назови 3 факта о Trino');

-- Analyze sentiment
SELECT llm.ai.ai_analyze_sentiment('I love Trino');

-- Classify
SELECT llm.ai.ai_classify('Buy now!', ARRAY['spam', 'not spam']);

-- Extract objects
SELECT llm.ai.ai_extract('John is 25 years old', ARRAY['name', 'age']);

-- Mask PII
SELECT llm.ai.ai_mask(
    'Contact me at 555-1234 or visit 123 Main St.',
    ARRAY['phone', 'address']
);

-- Translate
SELECT llm.ai.ai_translate('I like trino', 'ru');
```

## 5 Пробросы моделей по функциям

```
  catalogs:
  # Test 
    tpch: |
    connector.name=tpch
    tpch.splits-per-node=4

  # LLM 1
    llm_1: |
      connector.name=ai
      ai.provider=openai
      ai.model=qwen2.5:3b
      ai.openai.endpoint=http://172.18.0.1:11434
      ai.openai.api-key=ollama

      # example
      ai.classify.model=llm_1

  # LLM 2
    llm_2: |
      connector.name=ai
      ai.provider=openai
      ai.model=gpt-4o-mini
      ai.openai.endpoint=https://api.openai.com
      ai.openai.api-key=***
      
      # example
      ai.analyze-sentiment.model=llm_2
```
