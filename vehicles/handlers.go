package vehicles

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"workshop-api/db"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Vehicle struct {
	ID         int64   `json:"id"`
	CustomerID int64   `json:"customerId" binding:"required"`
	RegNo      string  `json:"regNo"      binding:"required"`
	Make       *string `json:"make,omitempty"`
	Model      *string `json:"model,omitempty"`
	Year       *int    `json:"year,omitempty"`
	VIN        *string `json:"vin,omitempty"`
	OdoReading *int    `json:"odoReading,omitempty"`
}

// POST /api/vehicles
// Creates a vehicle linked to an existing customer (FK).
func PostVehicle(c *gin.Context) {
	var in Vehicle
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}

	in.RegNo = strings.TrimSpace(in.RegNo)
	if in.RegNo == "" || in.CustomerID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "regNo and customerId are required"})
		return
	}

	ctx, cancel := context.WithTimeout(c, 3*time.Second)
	defer cancel()

	const q = `
		INSERT INTO vehicles (customer_id, reg_no, make, model, year, vin, odo_reading)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, customer_id, reg_no, make, model, year, vin, odo_reading;
	`
	var out Vehicle
	err := db.Pool.QueryRow(ctx, q,
		in.CustomerID, in.RegNo, in.Make, in.Model, in.Year, in.VIN, in.OdoReading,
	).Scan(&out.ID, &out.CustomerID, &out.RegNo, &out.Make, &out.Model, &out.Year, &out.VIN, &out.OdoReading)

	if err != nil {
		// Unique reg_no or FK failure
		var pge *pgconn.PgError
		if errors.As(err, &pge) {
			switch pge.Code {
			case "23505":
				c.JSON(http.StatusConflict, gin.H{"error": "regNo already exists"})
				return
			case "23503":
				c.JSON(http.StatusBadRequest, gin.H{"error": "customerId does not exist"})
				return
			}
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, out)
}

// GET /api/vehicles?regNo=RJ14%20AB%201234&customerId=123
// If neither filter is provided, returns latest 50 vehicles.
func GetVehicles(c *gin.Context) {
	regNo := strings.TrimSpace(c.Query("regNo"))
	custIDStr := strings.TrimSpace(c.Query("customerId"))
	limit := 50

	var custID *int64
	if custIDStr != "" {
		if v, err := strconv.ParseInt(custIDStr, 10, 64); err == nil && v > 0 {
			custID = &v
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "customerId must be a positive integer"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(c, 3*time.Second)
	defer cancel()

	var rows pgx.Rows
	var err error

	switch {
	case regNo != "" && custID != nil:
		rows, err = db.Pool.Query(ctx, `
			SELECT id, customer_id, reg_no, make, model, year, vin, odo_reading
			FROM vehicles
			WHERE reg_no = $1 AND customer_id = $2
			ORDER BY id DESC
			LIMIT $3
		`, regNo, *custID, limit)

	case regNo != "":
		rows, err = db.Pool.Query(ctx, `
			SELECT id, customer_id, reg_no, make, model, year, vin, odo_reading
			FROM vehicles
			WHERE reg_no = $1
			ORDER BY id DESC
			LIMIT $2
		`, regNo, limit)

	case custID != nil:
		rows, err = db.Pool.Query(ctx, `
			SELECT id, customer_id, reg_no, make, model, year, vin, odo_reading
			FROM vehicles
			WHERE customer_id = $1
			ORDER BY id DESC
			LIMIT $2
		`, *custID, limit)

	default:
		rows, err = db.Pool.Query(ctx, `
			SELECT id, customer_id, reg_no, make, model, year, vin, odo_reading
			FROM vehicles
			ORDER BY id DESC
			LIMIT $1
		`, limit)
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	out := make([]Vehicle, 0, 10)
	for rows.Next() {
		var v Vehicle
		if err := rows.Scan(&v.ID, &v.CustomerID, &v.RegNo, &v.Make, &v.Model, &v.Year, &v.VIN, &v.OdoReading); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": rows.Err().Error()})
		return
	}

	c.JSON(http.StatusOK, out)
}
