package customers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"workshop-api/db"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Data shape we accept/return in JSON
type Customer struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"    binding:"required"`
	Phone   string  `json:"phone"   binding:"required"`
	Email   *string `json:"email,omitempty"`
	Address *string `json:"address,omitempty"`
}

// POST /api/customers
// Creates a new customer. Phone is unique (DB constraint).
func PostCustomer(c *gin.Context) {
	var in Customer
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}

	// Basic trimming/validation
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" || in.Phone == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name and phone are required"})
		return
	}

	ctx, cancel := context.WithTimeout(c, 3*time.Second)
	defer cancel()

	const q = `
		INSERT INTO customers (name, phone, email, address)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, phone, email, address;
	`
	var out Customer
	err := db.Pool.QueryRow(ctx, q, in.Name, in.Phone, in.Email, in.Address).
		Scan(&out.ID, &out.Name, &out.Phone, &out.Email, &out.Address)

	if err != nil {
		// Catch Postgres unique violation cleanly (SQLSTATE 23505)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "phone already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, out)
}

// GET /api/customers?query=ro
// Returns up to 50 customers filtered by name/phone (case-insensitive).
func GetCustomers(c *gin.Context) {
	query := strings.TrimSpace(c.Query("query"))
	limit := 50

	ctx, cancel := context.WithTimeout(c, 3*time.Second)
	defer cancel()

	var rows pgx.Rows
	var err error

	if query == "" {
		rows, err = db.Pool.Query(ctx, `
			SELECT id, name, phone, email, address
			FROM customers
			ORDER BY id DESC
			LIMIT $1
		`, limit)
	} else {
		pat := "%" + query + "%"
		rows, err = db.Pool.Query(ctx, `
			SELECT id, name, phone, email, address
			FROM customers
			WHERE name  ILIKE $1 OR phone ILIKE $1
			ORDER BY id DESC
			LIMIT $2
		`, pat, limit)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	out := make([]Customer, 0, 10)
	for rows.Next() {
		var x Customer
		if err := rows.Scan(&x.ID, &x.Name, &x.Phone, &x.Email, &x.Address); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		out = append(out, x)
	}
	if rows.Err() != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": rows.Err().Error()})
		return
	}

	c.JSON(http.StatusOK, out)
}
