// Command advocate-billing-rcm-correct-invoicing bills legal work the way GST
// actually treats it.
//
// Legal services supplied by an advocate or a firm of advocates to a business
// entity are taxable in the hands of the client, not the advocate: the client
// pays the GST direct to the government and the advocate's bill shows none.
// Supplied to anybody who is not a business entity, or to a small one, the
// same service is exempt and nobody pays. Advocates routinely bill the wrong
// way round — adding 18% they then owe, or being paid 18% less than they
// expected — and separately have to chase the tax their clients deduct from
// their fees but do not always deposit.
//
// This tool issues the right document for each client, works out what the
// client should deduct, and reconciles what arrived against the annual tax
// statement (Form 168, or Form 26AS for years up to 2025-26) and the AIS.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: there is no telemetry, no update check, and no
// connection to the GST portal or the income-tax portal.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./advocate-billing-rcm-correct-invoicing-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("advocate-billing-rcm-correct-invoicing: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Advocate billing with RCM-correct invoicing and TDS")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
