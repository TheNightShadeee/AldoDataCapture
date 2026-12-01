package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// Struct untuk menangkap field harga dari JSON Stockbit
type StockbitResponse struct {
	Data struct {
		Symbol    string  `json:"symbol"`
		Close     float64 `json:"close"`
		LastPrice float64 `json:"lastprice"`
		Open      float64 `json:"open"`
		High      float64 `json:"high"`
		Low       float64 `json:"low"`
	} `json:"data"`
}

func fetchStockbit(ticker, token string) (float64, error) {
	url := fmt.Sprintf("https://exodus.api.stockbit.com/company-price-feed/v2/orderbook/companies/%s", ticker)

	// Buat req DULU di sini
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}

	// Baru pasang header-nya di bawah if err != nil
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://stockbit.com")
	req.Header.Set("Referer", "https://stockbit.com/")
	req.Header.Set("X-Platform", "web")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36")
	req.Header.Set("Authorization", "Bearer "+token)
	if err != nil {
		return 0, err
	}

	// Header agar terbaca seperti browser asli
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://stockbit.com")
	req.Header.Set("Referer", "https://stockbit.com/")
	req.Header.Set("X-Platform", "web")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36")
	req.Header.Set("Cookie", token)

	client := &http.Client{Timeout: 10 * time.Second}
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
		return 0, fmt.Errorf("status %d: %s", resp.StatusCode, string(body))
	}

	var result StockbitResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}

	// Cek field harga mana yang terisi (lastprice atau close)
	harga := result.Data.LastPrice
	if harga == 0 {
		harga = result.Data.Close
	}

	// Jika masih 0, tampilkan potongan JSON asli untuk dicek nama field-nya
	if harga == 0 {
		limit := min(len(body), 400)
		fmt.Println("DEBUG JSON:", string(body[:limit]))
	}

	return harga, nil
}

func main() {
	ctx := context.Background()

	// 1. Koneksi PostgreSQL
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "host=localhost port=5432 user=postgres password=4dm1n1234 dbname=datacapture sslmode=disable"
	}

	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		log.Fatal("Gagal konek DB: ", err)
	}
	defer conn.Close(ctx)
	fmt.Println("Konek ke PostgreSQL berhasil")

	// 2. Pastikan tabel tersedia
	_, err = conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS harga_saham (
		id SERIAL PRIMARY KEY,
		kode VARCHAR(10),
		harga NUMERIC,
		waktu TIMESTAMP DEFAULT NOW()
	)`)
	if err != nil {
		log.Fatal("Gagal bikin tabel: ", err)
	}

	// 3. Masukkan token baru (HANYA bagian eyJhbGci... tanpa "sb_social_access_token=" dan tanpa ";")
	token := `_tt_enable_cookie=1; _ttp=01M8PRR2EFW9S75GBCE4W0FP3V_.tt.1.1796060481999; G_ENABLED_IDPS=google; sb_is_social_logged_in=y; sb_social_access_token=eyJhbGciOiJSUzI1NiIsImtpZCI6ImExNWQ5OGE2LTdkYzgtNDM3NS05NDk0LTEyOWJlM2RlODVkNCIsInR5cCI6IkpXVCJ9.eyJkYXRhIjp7InVzZSI6Ik5pZ2h0U2hhZGVlZSIsImVtYSI6InRoZW5pZ2h0c2hhZGVlZUBnbWFpbC5jb20iLCJmdWwiOiJQdXR1IEFsZG8gQ2hyaXNuYSBBcmthbmFudGEgU3V3aWRhbmEiLCJzZXMiOiJGWXF0anFHVVJONk1XSkJ2IiwiZHZjIjoiZGQ1ZTBlOTdiMjViMjk3NWY2YTA3MTc1ZWI4ZGVmNTciLCJ1aWQiOjI3NTA4ODksImNvdSI6IklEIn0sImV4cCI6MTc5NjIzNTYyOSwiaWF0IjoxNzk2MTQ5MjI5LCJpc3MiOiJTVE9DS0JJVCIsImp0aSI6IjQ0YjIzYTMyLWM2M2EtNDY1OS04NDZjLWM2YmMxY2YwMWVmYiIsIm5iZiI6MTc5NjE0OTIyOSwidmVyIjoidjEifQ.aalqvKINC08annyX6HWJ039fViByiB19-uiabW5UrugOFfdio_8qOBfRrT-0PGgWiCrd2CLIPvWtBIfnnE6QWOq-s-bOWuB-7W48jh0aySJGM_su6RM3uRDLGsUXtsr2FeLaJk1TROclKRk8NryoSySensdh_Ag_tS0ytssDoTORgOv9Y6n1eBd3Am5bmVrJaLdu_2TV2HOHv4OaFI6RHIx6gOX4U-Z1rTJU-aYFO9Yf-3ylhjGeESo7AhDOJZU_X6jprV0iF30NL18TZ9ucAmdM3w6jtleXUgF21vp-S1KOa4ECRczSMUf1dvZ9dGJBAFO2F6p756ZUwgx5t5MdsQ; sb_social_refresh_token=eyJhbGciOiJSUzI1NiIsImtpZCI6ImExNWQ5OGE2LTdkYzgtNDM3NS05NDk0LTEyOWJlM2RlODVkNCIsInR5cCI6IkpXVCJ9.eyJkYXRhIjp7InR5cCI6InJlZnJlc2giLCJ1c2UiOiJOaWdodFNoYWRlZWUiLCJlbWEiOiJ0aGVuaWdodHNoYWRlZWVAZ21haWwuY29tIiwiZnVsIjoiUHV0dSBBbGRvIENocmlzbmEgQXJrYW5hbnRhIFN1d2lkYW5hIiwic2VzIjoiRllxdGpxR1VSTjZNV0pCdiIsImR2YyI6ImRkNWUwZTk3YjI1YjI5NzVmNmEwNzE3NWViOGRlZjU3IiwidWlkIjoyNzUwODg5LCJjb3UiOiJJRCJ9LCJleHAiOjE3OTY3NTQwMjksImlhdCI6MTc5NjE0OTIyOSwiaXNzIjoiU1RPQ0tCSVQiLCJqdGkiOiI0NGIyM2EzMi1jNjNhLTQ2NTktODQ2Yy1jNmJjMWNmMDFlZmIiLCJuYmYiOjE3OTYxNDkyMjksInZlciI6InYxIn0.Hkg2xOs3-yf8IW_T-ETumkHm1n3kaU6E7tHkTqs6n9DO1tI94txr4gMQLL-pmV937whbLOHeKdLjtHDSGgUGBgMtjYlXp0CtZ559eb2hjz0yjSuzXFihl_pXrTq2ctcX_m29ai4YppH5_o8hdcS2MToNmN2s3ZeGeYGjnRP9egCC50Z_W-XmUVw0mlA4jUen1XfmKDhjvIBWCXBkgtCM725oyMSbORkh2f_BfPFpHBGdZTAcK9AOBzUPlVYm9uWwAALUDWlLJWJo0X5uVsqyfJphKQY243LdHYYVns6WCEmjejOMaAvuobrypdgPflRtnENJi1-oHazRNJH_5UZrbA; crisp-client%2Fsession%2F44ed90bf-ce78-4f5f-a9f8-82e000538b9b=session_cda390c6-e838-439a-a1ee-719702251413%3ALvIyke37Fa8CjKdM19DRmcJ7FoGqU5%2BiIDy4O4KQXQo; WZRK_G=80d2bb093e53430ebae0db914eb14032; ttcsid=1796151044093::TUkSdKSEvAj-fXpXwnrX.5.1796151179140.0::1.133466.134665::0.0.0.0::0.0.0; ttcsid_C5P9ESLODNNK397VS21G=1796151044093::vxV8MLjpJkRLsWgLbARk.5.1796151179140.1; WZRK_S_6ZW-897-5R6Z=%7B%22p%22%3A4%2C%22s%22%3A1796151046%2C%22t%22%3A1796151179%7D`
	ticker := "BBCA"

	// 4. Tarik data dari Stockbit
	harga, err := fetchStockbit(ticker, token)
	if err != nil {
		log.Fatal("Gagal capture Stockbit: ", err)
	}
	fmt.Printf("Berhasil capture %s -> Harga: %.0f\n", ticker, harga)

	// 5. Simpan ke PostgreSQL
	_, err = conn.Exec(ctx, `INSERT INTO harga_saham (kode, harga) VALUES ($1, $2)`, ticker, harga)
	if err != nil {
		log.Fatal("Gagal insert: ", err)
	}

	var jumlah int
	conn.QueryRow(ctx, `SELECT COUNT(*) FROM harga_saham`).Scan(&jumlah)
	fmt.Println("Total data di tabel sekarang:", jumlah)
}
