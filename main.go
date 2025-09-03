package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"workshop-api/customers"
	"workshop-api/db"
	"workshop-api/jobcards"
	"workshop-api/vehicles"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func main() {
	if err := db.Connect(); err != nil {
		log.Fatal(err)
	}

	r := gin.Default()

	// 🔓 CORS: allow Netlify in production, * for quick MVP
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"}, // later: set your Netlify domain here
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))

	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	api := r.Group("/api")
	{
		api.POST("/customers", customers.PostCustomer)
		api.GET("/customers", customers.GetCustomers)

		api.POST("/vehicles", vehicles.PostVehicle)
		api.GET("/vehicles", vehicles.GetVehicles)

		api.POST("/job-cards", jobcards.PostJobCard)
		api.GET("/job-cards", jobcards.GetJobCards)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Println("listening on :" + port)
	if err := r.Run(":" + port); err != nil {
		log.Fatal(err)
	}
}
