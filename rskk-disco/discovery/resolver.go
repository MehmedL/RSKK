// Помощен пакет излагащ функционалностите на Consul които ни итересуват:
// Използвани променливи на средата
// CONSUL_URL - адрес на Consul по подразбиране http://localhost:8500
// DISCOVERY_CACHE_TTL - колко дълго се пази списъкът с инстанции (2s)
package discovery

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"time"
)

// ErrNoInstances се връща когато няма здрави инстанции.
var ErrNoInstances = errors.New("no healthy instances")

func IsNoInstances(err error) bool { return errors.Is(err, ErrNoInstances) }

// Instance е едина работеща инстанция на услуга.
type Instance struct {
	ID   string
	Name string
	Addr string // host:port
}

func ConsulURL() string { return getenv("CONSUL_URL", "http://localhost:8500") }

type Resolver struct {
	consulURL string
	cacheTTL  time.Duration

	mu    sync.Mutex
	cache map[string]*cacheEntry
}

type cacheEntry struct {
	instances []Instance
	fetchedAt time.Time
	next      int // брояч за round-robin
}

func NewResolver() *Resolver {
	ttl, err := time.ParseDuration(getenv("DISCOVERY_CACHE_TTL", "2s"))
	if err != nil {
		log.Fatalf("discovery: invalid DISCOVERY_CACHE_TTL: %v", err)
	}
	return &Resolver{consulURL: ConsulURL(), cacheTTL: ttl, cache: map[string]*cacheEntry{}}
}

// Resolve връща следващата здрава инстанция на услугата name.
func (r *Resolver) Resolve(ctx context.Context, name string) (Instance, error) {
	r.mu.Lock()
	entry := r.cache[name]
	fresh := entry != nil && time.Since(entry.fetchedAt) < r.cacheTTL
	r.mu.Unlock()

	if !fresh {
		instances, err := consulHealthyInstances(ctx, r.consulURL, name)
		r.mu.Lock()
		if err != nil {
			//Ако Consul ne отговори се връща кеширан списък
			if entry == nil {
				r.mu.Unlock()
				return Instance{}, fmt.Errorf("%s: consul unavailable: %w", name, err)
			}
			log.Printf("discovery: consul unavailable (%v), using stale list for %s", err, name)
			entry.fetchedAt = time.Now()
		} else {
			if entry == nil {
				entry = &cacheEntry{}
				r.cache[name] = entry
			}
			entry.instances = instances
			entry.fetchedAt = time.Now()
		}
		r.mu.Unlock()
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(entry.instances) == 0 {
		return Instance{}, fmt.Errorf("%s: %w", name, ErrNoInstances)
	}
	inst := entry.instances[entry.next%len(entry.instances)]
	entry.next++
	return inst, nil
}

// ReportFailure премахва отпаднала инстанция от локалния кеш
func (r *Resolver) ReportFailure(name string, inst Instance) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry := r.cache[name]; entry != nil {
		entry.instances = slices.DeleteFunc(slices.Clone(entry.instances),
			func(i Instance) bool { return i.ID == inst.ID })
		if len(entry.instances) == 0 {
			entry.fetchedAt = time.Time{}
		}
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
