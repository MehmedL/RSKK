package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var consulClient = &http.Client{Timeout: 2 * time.Second}

// Регистрация на услуги. Wrapper функции около функционалността предложена от Consul за регистриране на нови инстнации
//и следене задавето им.

// Извършва регистрация на инсанцията в Consul. Consul
// сам извиква GET /healthz на всеки 2 сек. и премаха отпадналите инстанции
type consulRegistration struct {
	consulURL string
	inst      Instance
}

// регистрира инстанцията и след това на всеки 5 s проверява дали Consul още го познава.
func (c *consulRegistration) run(ctx context.Context) {
	registered := false
	for {
		switch {
		case !registered:
			if err := c.register(ctx); err != nil {
				log.Printf("discovery: consul register %s failed: %v (will retry)", c.inst.ID, err)
			} else {
				registered = true
				log.Printf("discovery: registered %s at %s in consul", c.inst.ID, c.inst.Addr)
			}
		default:
			known, err := c.known(ctx)
			if err == nil && !known {
				log.Printf("discovery: consul forgot %s, re-registering", c.inst.ID)
				registered = false
				continue
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(retryInterval(registered)):
		}
	}
}

func retryInterval(registered bool) time.Duration {
	if registered {
		return 5 * time.Second
	}
	return 2 * time.Second
}

func (c *consulRegistration) register(ctx context.Context) error {
	host, portStr, _ := net.SplitHostPort(c.inst.Addr)
	port, _ := strconv.Atoi(portStr)
	body, _ := json.Marshal(map[string]any{
		"ID":      c.inst.ID,
		"Name":    c.inst.Name,
		"Address": host,
		"Port":    port,
		"Check": map[string]any{
			"HTTP":                           "http://" + c.inst.Addr + "/healthz",
			"Interval":                       "2s",
			"Timeout":                        "1s",
			"DeregisterCriticalServiceAfter": "30s",
		},
	})
	status, err := c.do(ctx, http.MethodPut, "/v1/agent/service/register", body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("consul returned %d", status)
	}
	return nil
}

func (c *consulRegistration) known(ctx context.Context) (bool, error) {
	status, err := c.do(ctx, http.MethodGet, "/v1/agent/service/"+url.PathEscape(c.inst.ID), nil)
	if err != nil {
		return false, err
	}
	return status == http.StatusOK, nil
}

func (c *consulRegistration) deregister(ctx context.Context) {
	status, err := c.do(ctx, http.MethodPut, "/v1/agent/service/deregister/"+url.PathEscape(c.inst.ID), nil)
	if err != nil || status != http.StatusOK {
		log.Printf("discovery: consul deregister %s failed: status %d, err %v", c.inst.ID, status, err)
		return
	}
	log.Printf("discovery: deregistered %s from consul", c.inst.ID)
}

func (c *consulRegistration) do(ctx context.Context, method, path string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.consulURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	resp, err := consulClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// Откриване на услуги чрез Consul

// consulHealthEntry е частта от отговора на /v1/health/service/{name}, която ни трябва.
type consulHealthEntry struct {
	Node struct {
		Address string `json:"Address"`
	} `json:"Node"`
	Service struct {
		ID      string `json:"ID"`
		Service string `json:"Service"`
		Address string `json:"Address"`
		Port    int    `json:"Port"`
	} `json:"Service"`
}

// consulHealthyInstances връща инстанциите ис услуга идентифициране със name, чиито health checks преминават.
func consulHealthyInstances(ctx context.Context, consulURL, name string) ([]Instance, error) {
	u := consulURL + "/v1/health/service/" + url.PathEscape(name) + "?passing=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := consulClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned %d", u, resp.StatusCode)
	}
	var entries []consulHealthEntry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, err
	}

	instances := make([]Instance, 0, len(entries))
	for _, e := range entries {
		host := e.Service.Address
		if host == "" {
			host = e.Node.Address
		}
		instances = append(instances, Instance{
			ID:   e.Service.ID,
			Name: e.Service.Service,
			Addr: net.JoinHostPort(host, strconv.Itoa(e.Service.Port)),
		})
	}
	// С демонстцаионна цел правим round-robin.
	slices.SortFunc(instances, func(a, b Instance) int { return strings.Compare(a.ID, b.ID) })
	return instances, nil
}
