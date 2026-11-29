// Package msclient llama a los microservicios internos con X-Internal-Secret.
package msclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

var httpClient = &http.Client{Timeout: 8 * time.Second}

// Error es una respuesta no-2xx de un microservicio.
type Error struct {
	Status int
	Body   map[string]any
}

func (e *Error) Error() string {
	return fmt.Sprintf("microservicio respondió %d: %v", e.Status, e.Body)
}

// Code devuelve el campo "error" del cuerpo, si existe.
func (e *Error) Code() string {
	s, _ := e.Body["error"].(string)
	return s
}

// Post envía in como JSON a baseURL+path y decodifica la respuesta en out (puede ser nil).
// Las respuestas no-2xx devuelven *Error.
func Post(ctx context.Context, baseURL, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", os.Getenv("INTERNAL_SECRET"))
	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo contactar %s: %w", baseURL, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		e := &Error{Status: res.StatusCode, Body: map[string]any{}}
		_ = json.Unmarshal(raw, &e.Body)
		return e
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}
