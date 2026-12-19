package discovery

import (
	"errors"
	"log"
	"net/http"
)

// Структурата използва http.RoundTripper за да третира името хоста в URL-а като логическо
//
//	име на услуга. Заявка към http://category-service/categories/1 се изпраща към адреса, който Resolver
//
// върне за "category-service".
type Transport struct {
	Resolver *Resolver
	Base     http.RoundTripper // ако е nil, се ползва http.DefaultTransport
	Retries  int
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	name := req.URL.Host

	attempts := 1
	if isRetryable(req) {
		attempts += t.Retries
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		inst, err := t.Resolver.Resolve(req.Context(), name)
		if err != nil {
			if lastErr != nil {
				return nil, errors.Join(lastErr, err)
			}
			return nil, err
		}

		out := req.Clone(req.Context())
		out.URL.Host = inst.Addr
		out.Host = inst.Addr

		resp, err := base.RoundTrip(out)
		if err == nil {
			log.Printf("discovery: %s %s -> %s (%s) request_id=%s",
				req.Method, name, inst.Addr, inst.ID, req.Header.Get("X-Request-ID"))
			return resp, nil
		}

		lastErr = err
		t.Resolver.ReportFailure(name, inst)
		if req.Context().Err() != nil {
			break // клиентът се е отказал; няма смисъл от нов опит
		}
		if attempt < attempts {
			log.Printf("discovery: %s at %s failed (%v), retrying with another instance (%d/%d)",
				name, inst.Addr, err, attempt, t.Retries)
		}
	}
	return nil, lastErr
}

func isRetryable(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return req.Body == nil || req.Body == http.NoBody
	}
	return false
}
