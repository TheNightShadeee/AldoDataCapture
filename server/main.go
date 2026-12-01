package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type Saham struct {
	Kode  string    `json:"kode"`
	Harga float64   `json:"harga"`
	Waktu time.Time `json:"waktu"`
}

func main() {
	_ = godotenv.Load()
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("Gagal konek DB: ", err)
	}
	defer pool.Close()

	r := gin.Default()

	// Tampilkan halaman dashboard
	r.GET("/", func(c *gin.Context) {
		c.File("server/index.html")
	})

	// Endpoint ringkasan statistik database
	r.GET("/api/summary", func(c *gin.Context) {
		var totalRows, uniqueTickers int
		var lastUpdate *time.Time

		pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(DISTINCT kode), MAX(waktu) FROM harga_saham`).Scan(&totalRows, &uniqueTickers, &lastUpdate)

		c.JSON(http.StatusOK, gin.H{
			"total_rows":     totalRows,
			"unique_tickers": uniqueTickers,
			"last_update":    lastUpdate,
		})
	})

	// Endpoint daftar harga terbaru per ticker (untuk Chart.js & Tabel)
	r.GET("/api/saham", func(c *gin.Context) {
		rows, err := pool.Query(ctx, `
			SELECT DISTINCT ON (kode) kode, harga, waktu
			FROM harga_saham
			WHERE kode != 'TEST'
			ORDER BY kode, waktu DESC
		`)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var data []Saham
		for rows.Next() {
			var s Saham
			if err := rows.Scan(&s.Kode, &s.Harga, &s.Waktu); err == nil {
				data = append(data, s)
			}
		}

		c.JSON(http.StatusOK, data)
	})

	log.Println("Dashboard berjalan di http://localhost:8080")
	r.Run(":8080")
}
