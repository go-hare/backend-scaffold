package boot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	consulapi "github.com/hashicorp/consul/api"
)

func TestHTTPRegistryRepeatedRegistrationKeepsService(t *testing.T) {
	var mu sync.Mutex
	services := map[string]*consulapi.AgentService{}
	consul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/v1/agent/service/register":
			var registration consulapi.AgentServiceRegistration
			if err := json.NewDecoder(r.Body).Decode(&registration); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			services[registration.ID] = &consulapi.AgentService{ID: registration.ID, Service: registration.Name, Address: registration.Address, Port: registration.Port}
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/v1/agent/service/deregister/"):
			delete(services, strings.TrimPrefix(r.URL.Path, "/v1/agent/service/deregister/"))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agent/services":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(services)
		default:
			http.NotFound(w, r)
		}
	}))
	defer consul.Close()

	registry, err := NewHertzHTTPRegistry(consul.URL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	info := HertzRegistryInfo("gateway", "127.0.0.1:7900")
	for i := 0; i < 2; i++ {
		if err := registry.Register(info); err != nil {
			t.Fatal(err)
		}
	}
	observer, err := NewConsulHTTPResolver(consul.URL)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := observer.client.Agent().Services()
	if err != nil {
		t.Fatal(err)
	}
	if service := registered["gateway-http-7900"]; service == nil || service.Address != "127.0.0.1" || service.Port != 7900 {
		t.Fatal("re-registering removed the active service from Consul")
	}
	if err := registry.Deregister(info); err != nil {
		t.Fatal(err)
	}
	registered, err = observer.client.Agent().Services()
	if err != nil {
		t.Fatal(err)
	}
	if len(registered) != 0 {
		t.Fatal("shutdown did not deregister the service")
	}
}

func TestHTTPServiceCheckUsesAPIHealth(t *testing.T) {
	check := HTTPServiceCheck("10.0.1.8", 8080, 3*time.Second)
	if check == nil {
		t.Fatal("nil check")
	}
	if check.HTTP != "http://10.0.1.8:8080/api/health" {
		t.Fatalf("HTTP=%q", check.HTTP)
	}
	if check.Method != "GET" {
		t.Fatalf("Method=%q", check.Method)
	}
	if check.Interval != "3s" {
		t.Fatalf("Interval=%q", check.Interval)
	}
	if strings.TrimSpace(check.TCP) != "" {
		t.Fatalf("TCP check must stay empty, got %q", check.TCP)
	}
}

func TestAdvertiseAddrLeavesExplicitHost(t *testing.T) {
	if got := AdvertiseAddr("10.1.2.3:8080", "ignored"); got != "10.1.2.3:8080" {
		t.Fatalf("got %s", got)
	}
}
