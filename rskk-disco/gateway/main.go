// Входната точка за клиентите. Клиентите занят само за gateway-а
// http://localhost:9080/api/... адресите на услугите остават
//
//	/api/categories... се предава на category-service и префиксът /api се премахва
//	/api/products... се предава на product-service и префиксът /api се премахва
//	GET /api/products/{id} -> API композиция връща се продукт + неговата категория
//	GET /healthz -> състояние на gateway-а (не изисква API ключ)
//
// Откриване на услугите: адресите на екземплярите идват от Consul
// (CONSUL_URL). Всяка заявка отива към следващия здрав екземпляр
// (round-robin); при грешка идемпотентните заявки се повтарят към друг.
//
// Самият gateway НЕ се регистрира: той е единствената входна точка с
// фиксиран и известен на клиентите адрес.

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"discovery"
)

var (
	// Логически имена вместо адреси. Хостът се превръща в адрес на конкретен
	// екземпляр от discovery.Transport при всяка заявка.
	categoryURL = mustParseURL("http://category-service")
	productURL  = mustParseURL("http://product-service")

	// Общ transport за proxy и за извикванията при композиция.
	// Без таймаути една бавна услуга може да блокира всички връзки на gateway-а.
	baseTransport = &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		ResponseHeaderTimeout: 5 * time.Second,
		MaxIdleConnsPerHost:   20,
	}
	transport  *discovery.Transport
	httpClient *http.Client
)

func main() {
	port := getenv("PORT", "9080")
	apiKey := getenv("API_KEY", "palachinki")

	// Retries: идемпотентна заявка към мъртъв екземпляр се повтаря към друг.
	transport = &discovery.Transport{Resolver: discovery.NewResolver(), Base: baseTransport, Retries: 2}
	httpClient = &http.Client{Transport: transport, Timeout: 5 * time.Second}

	mux := http.NewServeMux()

	// Маршрутизация: StripPrefix превръща /api/products/1 в /products/1, преди
	// заявката да бъде препратена. Query string-ът се запазва от ReverseProxy.
	categories := http.StripPrefix("/api", newProxy(categoryURL))
	products := http.StripPrefix("/api", newProxy(productURL))
	mux.Handle("/api/categories", categories)
	mux.Handle("/api/categories/", categories)
	mux.Handle("/api/products", products)
	mux.Handle("/api/products/", products)

	// По-специфичен от "/api/products/", затова GET /api/products/{id} за създава тук
	// тук, а PUT/PATCH/DELETE по същия път продължават да се предават към product-service.
	mux.HandleFunc("GET /api/products/{id}", productDetails)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Верига от middleware за проследяване на грешки
	// requestID -> logging -> auth -> router
	handler := requestID(logging(apiKeyAuth(apiKey, mux)))

	log.Printf("Gateway listening on :%s (consul %s)", port, discovery.ConsulURL())
	log.Fatal(http.ListenAndServe(":"+port, handler))
}

func newProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("proxy error to %s: %v", target.Host, err)
			if discovery.IsNoInstances(err) {
				writeError(w, http.StatusServiceUnavailable, "no instances of "+target.Host)
				return
			}
			writeError(w, http.StatusBadGateway, "upstream service unavailable")
		},
	}
}

// ---------------------------------------------------------------------------
// API композиция
// ---------------------------------------------------------------------------

type category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type productDetailsResponse struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	Price      float64   `json:"price"`
	CategoryID int       `json:"category_id"`
	Category   *category `json:"category"` // null, ако category-service не отпадне
}

// productDetails сглобява един отговор от две услуги, така че клиентът прави
// една заявка вместо две. Product-service вече не трябва да знае за категориите
func productDetails(w http.ResponseWriter, r *http.Request) {
	var p productDetailsResponse
	status, body, err := fetchJSON(r, productURL.JoinPath("products", r.PathValue("id")), &p)
	if err != nil {
		writeError(w, http.StatusBadGateway, "product service unavailable")
		return
	}
	if status != http.StatusOK {
		// Предаваме 400/404 от product-service без промяна.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(body)
		return
	}

	// Graceful degradation: ако категорията не може да се зареди, пак връщаме
	// продукта с "category": null, вместо цялата заявка да се провали.
	var c category
	status, _, err = fetchJSON(r, categoryURL.JoinPath("categories", fmt.Sprint(p.CategoryID)), &c)
	if err == nil && status == http.StatusOK {
		p.Category = &c
	} else {
		log.Printf("product %d: category %d unavailable (status %d, err %v)", p.ID, p.CategoryID, status, err)
	}

	writeJSON(w, http.StatusOK, p)
}

// fetchJSON прави GET заявка към URL-ът u и декодира отговор 200 във v. Връща статус
// кода и суровото тяло, за да може извикващият да препрати отговор с грешка
func fetchJSON(r *http.Request, u *url.URL, v any) (int, []byte, error) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, v); err != nil {
			return 0, nil, err
		}
	}
	return resp.StatusCode, body, nil
}

// ---------------------------------------------------------------------------
// Middleware
// ---------------------------------------------------------------------------

// requestID дава на всяка заявка X-Request-ID (запазва този, изпратен от
// клиента) и го връща в отговора. Услугите го логват, което позволява
// проследяване едно извикване през цялата система.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			b := make([]byte, 8)
			rand.Read(b)
			id = hex.EncodeToString(b)
			r.Header.Set("X-Request-ID", id)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r)
	})
}

// statusRecorder запомня статус кода, за да може logging да го отпечата.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d request_id=%s (%s)",
			r.Method, r.URL.RequestURI(), rec.status, r.Header.Get("X-Request-ID"), time.Since(start))
	})
}

// apiKeyAuth отхвърля заявките без валиден хедър X-API-Key с 401.
// Удостоверяването става веднъж, на входа; услугите зад gateway-я също могат
// да приемат, че достигналите до тях заявки са удостоверени.
func apiKeyAuth(apiKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" { // Aко само искаме да проверим здравето на услугата
			next.ServeHTTP(w, r)
			return
		}
		got := r.Header.Get("X-API-Key")
		if subtle.ConstantTimeCompare([]byte(got), []byte(apiKey)) != 1 {
			writeError(w, http.StatusUnauthorized, "missing or invalid API key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// Помощни функции
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func mustParseURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		log.Fatalf("invalid URL %q: %v", s, err)
	}
	return u
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
