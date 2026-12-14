package main

import (
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

//go:embed index.html
var staticFS embed.FS

var trino = &TrinoClient{
	Endpoint: "http://localhost:8080",
	User:     "admin",
	Catalog:  "tpch",
	Schema:   "tiny",
}

func esc(s string) string { return strings.ReplaceAll(s, "'", "''") }

func arr(s string) string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, "'"+esc(strings.TrimSpace(p))+"'")
	}
	return "ARRAY[" + strings.Join(out, ",") + "]"
}

func buildSQL(scenario, input string) (string, error) {
	switch scenario {
	case "gen":
		return "SELECT llm.ai.ai_gen('" + esc(input) + "') AS result", nil
	case "sentiment":
		return "SELECT llm.ai.ai_analyze_sentiment('" + esc(input) + "') AS result", nil
	case "classify":
		p := strings.SplitN(input, "|", 2)
		if len(p) != 2 {
			return "", badInput{"classify: ждём 'текст|a,b'"}
		}
		return "SELECT llm.ai.ai_classify('" + esc(p[0]) + "', " + arr(p[1]) + ") AS result", nil
	case "extract":
		p := strings.SplitN(input, "|", 2)
		if len(p) != 2 {
			return "", badInput{"extract: ждём 'текст|a,b'"}
		}
		return "SELECT llm.ai.ai_extract('" + esc(p[0]) + "', " + arr(p[1]) + ") AS result", nil
	case "grammar":
		return "SELECT llm.ai.ai_fix_grammar('" + esc(input) + "') AS result", nil
	case "mask":
		p := strings.SplitN(input, "|", 2)
		if len(p) != 2 {
			return "", badInput{"mask: ждём 'текст|a,b'"}
		}
		return "SELECT llm.ai.ai_mask('" + esc(p[0]) + "', " + arr(p[1]) + ") AS result", nil
	case "translate":
		p := strings.SplitN(input, "|", 2)
		if len(p) != 2 {
			return "", badInput{"translate: ждём 'текст|lang'"}
		}
		return "SELECT llm.ai.ai_translate('" + esc(p[0]) + "', '" + esc(p[1]) + "') AS result", nil
	case "tpch":
		return "SELECT orderkey, comment, " +
			"llm.ai.ai_analyze_sentiment(comment) AS sentiment " +
			"FROM tpch.tiny.orders WHERE comment <> '' LIMIT 5", nil
	default:
		return "", badInput{"неизвестный сценарий: " + scenario}
	}
}

type badInput struct{ msg string }

func (e badInput) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func handleAI(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sql, err := buildSQL(q.Get("scenario"), q.Get("input"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	rows, err := trino.Query(sql)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "sql": sql})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sql": sql, "rows": rows})
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	page, _ := staticFS.ReadFile("index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/ai", handleAI)
	log.Println("AI UI на http://localhost:8081")
	log.Fatal(http.ListenAndServe(":8081", mux))
}
