package jobcards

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

/*
Postgres enums used in DB:
  job_status:      'NEW','IN_PROGRESS','READY','DELIVERED'
  payment_mode:    'CASH','UPI','CARD','BANK'
  payment_status:  'PENDING','PARTIAL','PAID'
*/

type JobCard struct {
	ID              int64      `json:"id"`
	CustomerID      int64      `json:"customerId" binding:"required"`
	VehicleID       int64      `json:"vehicleId"  binding:"required"`
	Complaint       string     `json:"complaint"  binding:"required"`
	Notes           *string    `json:"notes,omitempty"`
	Status          *string    `json:"status,omitempty"` // defaults to NEW if nil
	BillingEstimate *float64   `json:"billingEstimate,omitempty"`
	BillingTotal    *float64   `json:"billingTotal,omitempty"`
	BillingPaid     *float64   `json:"billingPaid,omitempty"`
	PaymentMode     *string    `json:"paymentMode,omitempty"`   // CASH/UPI/CARD/BANK
	PaymentStatus   *string    `json:"paymentStatus,omitempty"` // defaults to PENDING if nil
	CreatedAt       *time.Time `json:"createdAt,omitempty"`
	UpdatedAt       *time.Time `json:"updatedAt,omitempty"`

	// Optional expanded fields (when we SELECT with JOIN)
	CustomerName *string `json:"customerName,omitempty"`
	RegNo        *string `json:"regNo,omitempty"`
}

// --- Helpers ---

func parseInt64Ptr(s string) (*int64, error) {
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func parseTimePtrYYYYMMDD(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	// from=2025-09-03  → interpret as start of day UTC (DB stores tz)
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// --- Handlers ---

// POST /api/job-cards
func PostJobCard(c *gin.Context) {
	var in JobCard
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}

	in.Complaint = strings.TrimSpace(in.Complaint)
	if in.CustomerID <= 0 || in.VehicleID <= 0 || in.Complaint == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "customerId, vehicleId, and complaint are required"})
		return
	}

	ctx, cancel := context.WithTimeout(c, 3*time.Second)
	defer cancel()

	const q = `
		INSERT INTO job_cards
			(customer_id, vehicle_id, complaint, notes, status,
			 billing_estimate, billing_total, billing_paid, payment_mode, payment_status)
		VALUES
			($1,$2,$3,$4,
			 COALESCE($5,'NEW')::job_status,
			 $6,$7,$8,
			 $9::payment_mode,
			 COALESCE($10,'PENDING')::payment_status)
		RETURNING id, customer_id, vehicle_id, complaint, notes, status,
		          billing_estimate, billing_total, billing_paid, payment_mode, payment_status,
		          created_at, updated_at;
	`

	var out JobCard
	err := db.Pool.QueryRow(ctx, q,
		in.CustomerID, in.VehicleID, in.Complaint, in.Notes, in.Status,
		in.BillingEstimate, in.BillingTotal, in.BillingPaid,
		in.PaymentMode, in.PaymentStatus,
	).Scan(
		&out.ID, &out.CustomerID, &out.VehicleID, &out.Complaint, &out.Notes, &out.Status,
		&out.BillingEstimate, &out.BillingTotal, &out.BillingPaid, &out.PaymentMode, &out.PaymentStatus,
		&out.CreatedAt, &out.UpdatedAt,
	)

	if err != nil {
		var pge *pgconn.PgError
		if errors.As(err, &pge) {
			switch pge.Code {
			case "23503":
				// FK violation: bad customerId or vehicleId
				c.JSON(http.StatusBadRequest, gin.H{"error": "customerId or vehicleId does not exist"})
				return
			case "22P02":
				// invalid_text_representation (e.g., bad enum string)
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid enum value for status/payment fields"})
				return
			}
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, out)
}

// GET /api/job-cards?status=READY&from=2025-09-01&to=2025-09-03&regNo=RJ14%20AB%201234&phone=9899...
func GetJobCards(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status")) // optional ENUM string
	fromStr := strings.TrimSpace(c.Query("from"))  // YYYY-MM-DD
	toStr := strings.TrimSpace(c.Query("to"))      // YYYY-MM-DD (exclusive)
	regNo := strings.TrimSpace(c.Query("regNo"))   // optional exact reg no
	phone := strings.TrimSpace(c.Query("phone"))   // optional exact phone

	from, err := parseTimePtrYYYYMMDD(fromStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "from must be YYYY-MM-DD"})
		return
	}
	to, err := parseTimePtrYYYYMMDD(toStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "to must be YYYY-MM-DD"})
		return
	}

	ctx, cancel := context.WithTimeout(c, 4*time.Second)
	defer cancel()

	// Build filters in SQL with NULL-friendly checks.
	// We join customers & vehicles for convenience columns in the response.
	const base = `
		SELECT
			jc.id, jc.customer_id, jc.vehicle_id, jc.complaint, jc.notes, jc.status,
			jc.billing_estimate, jc.billing_total, jc.billing_paid, jc.payment_mode, jc.payment_status,
			jc.created_at, jc.updated_at,
			c.name as customer_name, v.reg_no as reg_no
		FROM job_cards jc
		JOIN customers c ON c.id = jc.customer_id
		JOIN vehicles  v ON v.id = jc.vehicle_id
		WHERE
			($1::job_status IS NULL OR jc.status = $1::job_status)
		AND ($2::timestamptz IS NULL OR jc.created_at >= $2::timestamptz)
		AND ($3::timestamptz IS NULL OR jc.created_at <  $3::timestamptz)
		AND ($4::text IS NULL OR v.reg_no = $4)
		AND ($5::text IS NULL OR c.phone = $5)
		ORDER BY jc.created_at DESC
		LIMIT 100
	`

	var rows pgx.Rows
	rows, err = db.Pool.Query(ctx, base,
		nilIfEmpty(status),
		nilIfTime(from),
		nilIfTime(to),
		nilIfEmpty(regNo),
		nilIfEmpty(phone),
	)
	if err != nil {
		// invalid enum value for status would hit here
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	out := make([]JobCard, 0, 20)
	for rows.Next() {
		var x JobCard
		if err := rows.Scan(
			&x.ID, &x.CustomerID, &x.VehicleID, &x.Complaint, &x.Notes, &x.Status,
			&x.BillingEstimate, &x.BillingTotal, &x.BillingPaid, &x.PaymentMode, &x.PaymentStatus,
			&x.CreatedAt, &x.UpdatedAt, &x.CustomerName, &x.RegNo,
		); err != nil {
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

// helpers for nullable params
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func nilIfTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}
