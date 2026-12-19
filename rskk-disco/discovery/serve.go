package discovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// ServeOptions описва една услуга, която трябва да бъде открита от другите.
type ServeOptions struct {
	Name        string
	DefaultPort string
	Handler     http.Handler
	Health      func(ctx context.Context) error
}

// Utility функция която пуска HTTP сървъра. Използва се от услугите които ще бъдата откриване
// променливи на средата които се използват:
// PORT - порт за слушане (0 = използва се свободен порт)
// ADVERTISE_HOST - хост, под който другите да достъпват услугата (127.0.0.1)
// INSTANCE_ID - id на инстанцията (по подразбиране <name>-<random>)
// CONSUL_URL - адрес на Consul (http://localhost:8500)
func Serve(opts ServeOptions) error {
	ln, err := net.Listen("tcp", ":"+getenv("PORT", opts.DefaultPort))
	if err != nil {
		return err
	}
	// При PORT=0 портът се избира от ОС и се научава едва тук, затова
	// клиентите могат да го научат само от директорията.
	port := ln.Addr().(*net.TCPAddr).Port
	addr := net.JoinHostPort(getenv("ADVERTISE_HOST", "127.0.0.1"), strconv.Itoa(port))
	id := getenv("INSTANCE_ID", opts.Name+"-"+randomHex(3))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler(opts.Health))
	mux.Handle("/", opts.Handler)

	srv := &http.Server{Handler: withInstanceID(id, mux)}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	log.Printf("%s listening on %s (instance %s)", opts.Name, addr, id)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reg := &consulRegistration{consulURL: ConsulURL(), inst: Instance{ID: id, Name: opts.Name, Addr: addr}}
	go reg.run(ctx)

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	log.Printf("%s: shutting down", id)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// graceful deregistration
	reg.deregister(shutdownCtx)
	return srv.Shutdown(shutdownCtx)
}

func healthHandler(health func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if health != nil {
			if err := health(r.Context()); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				json.NewEncoder(w).Encode(map[string]string{"status": "unhealthy", "error": err.Error()})
				return
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// добавя хедър X-Instance-ID към всеки отговор, за да се вижда коя инстанция е обслужила заявката
func withInstanceID(id string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Instance-ID", id)
		next.ServeHTTP(w, r)
	})
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
