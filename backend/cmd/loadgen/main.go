// loadgen — dependency-free performance benchmark for the ingestion and
// listing paths. Reports p50/p95/p99 latencies and throughput.
//
// Usage: go run ./cmd/loadgen -n 500 -c 20 -hmac <secret>
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

func main() {
	n := flag.Int("n", 500, "total requests")
	c := flag.Int("c", 20, "concurrency")
	base := flag.String("base", "http://localhost:8080/api/v1", "API base")
	hmacSecret := flag.String("hmac", "", "webhook HMAC secret")
	email := flag.String("email", "admin@company.com", "login email")
	password := flag.String("password", "soar-admin-3f6b5e12", "login password")
	flag.Parse()

	client := &http.Client{Timeout: 15 * time.Second}

	// Login for authenticated calls.
	lb, _ := json.Marshal(map[string]string{"email": *email, "password": *password})
	resp, err := client.Post(*base+"/auth/login", "application/json", bytes.NewReader(lb))
	if err != nil {
		fmt.Println("login failed:", err)
		return
	}
	var lr struct {
		AccessToken string `json:"accessToken"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&lr)
	resp.Body.Close()
	auth := "Bearer " + lr.AccessToken

	fmt.Printf("loadgen: %d requests, %d concurrent\n", *n, *c)

	// --- Ingestion benchmark (HMAC webhook) ---
	latencies := make([]int64, 0, *n)
	var mu sync.Mutex
	var codes = map[int]int{}
	start := time.Now()
	sem := make(chan struct{}, *c)
	var wg sync.WaitGroup
	for i := 0; i < *n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			payload := fmt.Sprintf(`{"title":"Loadgen event %d","description":"perf test","severity":"low","confidence":10,"category":"other","external_id":"loadgen-%d-%d","asset":{"hostname":"LOAD-GEN"}}`, i, time.Now().UnixNano(), i)
			lat := postIngest(client, *base, *hmacSecret, payload)
			mu.Lock()
			latencies = append(latencies, lat)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	ingestDur := time.Since(start)

	fmt.Printf("\n=== Ingestion (HMAC webhook) ===\n")
	printStats(latencies, ingestDur)

	// --- Listing benchmark ---
	latencies = latencies[:0]
	start = time.Now()
	for i := 0; i < *n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			req, _ := http.NewRequest("GET", *base+"/alerts?limit=50", nil)
			req.Header.Set("Authorization", auth)
			t0 := time.Now()
			r, err := client.Do(req)
			lat := time.Since(t0).Milliseconds()
			if err == nil {
				io.Copy(io.Discard, r.Body)
				mu.Lock()
				codes[r.StatusCode]++
				latencies = append(latencies, lat)
				mu.Unlock()
				r.Body.Close()
			}
		}()
	}
	wg.Wait()
	listDur := time.Since(start)
	fmt.Printf("\n=== Listing (authenticated) ===\n")
	printStats(latencies, listDur)
}

func postIngest(client *http.Client, base, secret, payload string) int64 {
	t0 := time.Now()
	req, _ := http.NewRequest("POST", base+"/ingest/webhook/demo", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		t := time.Now().Unix()
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(fmt.Sprintf("%d.", t)))
		mac.Write([]byte(payload))
		sig := hex.EncodeToString(mac.Sum(nil))
		req.Header.Set("X-SOAR-Signature", fmt.Sprintf("t=%d,v1=%s", t, sig))
	}
	r, err := client.Do(req)
	if err != nil {
		return -1
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	return time.Since(t0).Milliseconds()
}

func printStats(lat []int64, dur time.Duration) {
	if len(lat) == 0 {
		fmt.Println("no samples")
		return
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	p := func(q float64) int64 {
		idx := int(q * float64(len(lat)-1))
		return lat[idx]
	}
	tps := float64(len(lat)) / dur.Seconds()
	var sum int64
	for _, v := range lat {
		sum += v
	}
	fmt.Printf("count=%d  throughput=%.0f req/s  avg=%dms  p50=%dms  p95=%dms  p99=%dms  max=%dms\n",
		len(lat), tps, sum/int64(len(lat)), p(0.50), p(0.95), p(0.99), lat[len(lat)-1])
}
