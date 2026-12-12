package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type TrinoClient struct {
	Endpoint string
	User     string
	Catalog  string
	Schema   string
}

type statementResponse struct {
	ID      string `json:"id"`
	NextURI string `json:"nextUri"`
	Columns []struct {
		Name string `json:"name"`
	} `json:"columns"`
	Data  [][]any `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *TrinoClient) Query(sql string) ([]map[string]any, error) {
	req, err := http.NewRequest(http.MethodPost, c.Endpoint+"/v1/statement", strings.NewReader(sql))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Trino-User", c.User)
	req.Header.Set("X-Trino-Catalog", c.Catalog)
	req.Header.Set("X-Trino-Schema", c.Schema)
	req.Header.Set("X-Trino-Source", "go-ai-app")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var rows []map[string]any
	var cols []string
	next := ""

	for {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		var sr statementResponse
		if err := json.Unmarshal(body, &sr); err != nil {
			return nil, fmt.Errorf("trino decode: %w (body: %s)", err, string(body))
		}
		if sr.Error != nil {
			return nil, fmt.Errorf("trino: %s", sr.Error.Message)
		}
		if len(sr.Columns) > 0 && len(cols) == 0 {
			for _, col := range sr.Columns {
				cols = append(cols, col.Name)
			}
		}
		for _, r := range sr.Data {
			m := make(map[string]any, len(cols))
			for i, v := range r {
				if i < len(cols) {
					m[cols[i]] = v
				}
			}
			rows = append(rows, m)
		}
		if sr.NextURI == "" {
			break
		}
		next = sr.NextURI
		req, _ = http.NewRequest(http.MethodGet, next, nil)
		req.Header.Set("X-Trino-User", c.User)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}
