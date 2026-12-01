package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type StockbitResponse struct {
	Data struct {
		Symbol    string  `json:"symbol"`
		Close     float64 `json:"close"`
		LastPrice float64 `json:"lastprice"`
	} `json:"data"`
}

type TokenManager struct {
	mu           sync.RWMutex
	accessToken  string
	refreshToken string
}

func (tm *TokenManager) Get() string {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.accessToken
}

func (tm *TokenManager) Refresh(client *http.Client, failedToken string) (string, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if tm.accessToken != failedToken {
		return tm.accessToken, nil
	}

	req, err := http.NewRequest("POST", "https://exodus.api.stockbit.com/login/v6/refresh", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://stockbit.com")
	req.Header.Set("Referer", "https://stockbit.com/")
	req.Header.Set("X-Platform", "web")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36")
	req.Header.Set("Authorization", "Bearer "+tm.refreshToken)

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gagal refresh token: status %d", resp.StatusCode)
	}

	var res struct {
		Data struct {
			Access struct {
				Token string `json:"token"`
			} `json:"access"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", err
	}
	if res.Data.Access.Token == "" {
		return "", fmt.Errorf("token baru kosong dari response refresh")
	}

	tm.accessToken = res.Data.Access.Token
	fmt.Println(">>> [AUTO-REFRESH] Berhasil dapat access token baru!")
	return tm.accessToken, nil
}

func loadTickers(filename string) ([]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var tickers []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		t := strings.TrimSpace(strings.ToUpper(scanner.Text()))
		if t != "" {
			tickers = append(tickers, t)
		}
	}
	return tickers, scanner.Err()
}

func fetchStockbit(client *http.Client, ticker, token string) (float64, error) {
	url := fmt.Sprintf("https://exodus.api.stockbit.com/company-price-feed/v2/orderbook/companies/%s", ticker)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://stockbit.com")
	req.Header.Set("Referer", "https://stockbit.com/")
	req.Header.Set("X-Platform", "web")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}

	var result StockbitResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}

	harga := result.Data.LastPrice
	if harga == 0 {
		harga = result.Data.Close
	}
	return harga, nil
}

func runBatch(ctx context.Context, pool *pgxpool.Pool, client *http.Client, tickers []string, tm *TokenManager) {
	const numWorkers = 5
	jobs := make(chan string, len(tickers))
	var wg sync.WaitGroup
	var sukses, gagal atomic.Int32

	startTime := time.Now()

	for w := 1; w <= numWorkers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for ticker := range jobs {
				currentToken := tm.Get()
				harga, err := fetchStockbit(client, ticker, currentToken)

				// Auto-refresh jika kena 401
				if err != nil && strings.Contains(err.Error(), "status 401") && tm.refreshToken != "" {
					newToken, refErr := tm.Refresh(client, currentToken)
					if refErr == nil {
						harga, err = fetchStockbit(client, ticker, newToken)
					} else {
						fmt.Printf("[Worker %d] Gagal auto-refresh: %v\n", workerID, refErr)
					}
				}

				if err != nil {
					gagal.Add(1)
					fmt.Printf("[Worker %d] GAGAL %s: %v\n", workerID, ticker, err)
				} else {
					_, dbErr := pool.Exec(ctx, `
						INSERT INTO harga_saham (kode, harga, waktu)
						VALUES ($1, $2, NOW())
						ON CONFLICT (kode) DO UPDATE
						SET harga = EXCLUDED.harga, waktu = NOW()
					`, ticker, harga)

					if dbErr != nil {
						gagal.Add(1)
						fmt.Printf("[Worker %d] DB ERROR %s: %v\n", workerID, ticker, dbErr)
					} else {
						sukses.Add(1)
						fmt.Printf("[Worker %d] OK %-5s -> Rp %.0f\n", workerID, ticker, harga)
					}
				}
				time.Sleep(300 * time.Millisecond)
			}
		}(w)
	}

	for _, t := range tickers {
		jobs <- t
	}
	close(jobs)

	wg.Wait()
	fmt.Printf("Putaran selesai dalam %v | Sukses: %d | Gagal: %d\n", time.Since(startTime).Round(time.Second), sukses.Load(), gagal.Load())
}

func main() {
	_ = godotenv.Load()
	ctx := context.Background()

	dbURL := os.Getenv("DATABASE_URL")
	accessToken := strings.TrimSpace(os.Getenv("STOCKBIT_TOKEN"))
	refreshToken := strings.TrimSpace(os.Getenv("STOCKBIT_REFRESH_TOKEN"))

	if dbURL == "" || accessToken == "" {
		log.Fatal("Pastikan DATABASE_URL dan STOCKBIT_TOKEN sudah diisi di file .env")
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatal("Gagal konek DB Pool: ", err)
	}
	defer pool.Close()

	// Sesuaikan ke "ticker.txt" jika nama file kamu tanpa huruf 's'
	tickers, err := loadTickers("tickers.txt")
	if err != nil {
		log.Fatal("Gagal baca file ticker: ", err)
	}

	tm := &TokenManager{
		accessToken:  accessToken,
		refreshToken: refreshToken,
	}

	client := &http.Client{Timeout: 10 * time.Second}

	for putaran := 1; ; putaran++ {
		fmt.Printf("\n=== PUTARAN #%d (%s) | %d Ticker ===\n", putaran, time.Now().Format("15:04:05"), len(tickers))
		runBatch(ctx, pool, client, tickers, tm)

		fmt.Println("Menunggu 5 detik sebelum putaran berikutnya...")
		time.Sleep(5 * time.Second)
	}
}
