package main

import (
	"flag"
	"log"

	"smarttest/internal/history"
)

func main() {
	instance := flag.String("instance", "", "node name for the instance label (required)")
	url := flag.String("url", "", "Prometheus import endpoint (default stdout)")
	flag.Parse()
	if *instance == "" {
		log.Fatal("-instance is required")
	}
	if err := history.Report(flag.Args(), *instance, *url); err != nil {
		log.Fatal(err)
	}
}
