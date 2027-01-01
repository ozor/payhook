// Command sendhook sends a signed test webhook to a running payhook,
// the way a payment provider would.
//
//	go run ./cmd/sendhook -event evt_1 -type payment.created -payment pay_1
//	go run ./cmd/sendhook -event evt_1 -type payment.created -payment pay_1 -repeat 3   # duplicates
//	go run ./cmd/sendhook -event evt_2 -type payment.authorized -payment pay_1 -age 10m # replay, rejected
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/ozor/payhook/internal/signature"
)

func main() {
	var (
		url       = flag.String("url", "http://localhost:8080", "payhook base URL")
		provider  = flag.String("provider", "paybox", "provider name")
		secret    = flag.String("secret", "dev-secret", "provider secret")
		eventID   = flag.String("event", "", "event id (required)")
		eventType = flag.String("type", "payment.created", "event type")
		paymentID = flag.String("payment", "", "payment id (required)")
		amount    = flag.Int64("amount", 1999, "amount in minor units")
		currency  = flag.String("currency", "USD", "ISO 4217 currency")
		repeat    = flag.Int("repeat", 1, "send the same request this many times")
		age       = flag.Duration("age", 0, "sign as if the request was made this long ago")
	)
	flag.Parse()
	if *eventID == "" || *paymentID == "" {
		flag.Usage()
		os.Exit(2)
	}

	body, err := json.Marshal(map[string]any{
		"event_id":   *eventID,
		"type":       *eventType,
		"payment_id": *paymentID,
		"amount":     *amount,
		"currency":   *currency,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sig := signature.Sign([]byte(*secret), body, time.Now().Add(-*age))

	for i := 0; i < *repeat; i++ {
		req, err := http.NewRequest(http.MethodPost, *url+"/webhooks/"+*provider, bytes.NewReader(body))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Signature", sig)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Printf("%d %s", resp.StatusCode, out)
	}
}
