package main

import (
	"fmt"
	"log"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/publishers"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
)

// quoteAnswerRequests is how many requests one IP may make to the public
// quote answering page a minute: enough to read, download and answer,
// too few to guess links.
const quoteAnswerRequests = 30

// channelContactRequests is how many calls a shop's server makes to the
// contact API a minute (#344): one per customer action, plenty for a shop,
// too few to walk a list of email addresses.
const channelContactRequests = 120

// An order a shop's server asks a WhatsApp link for before it was imported
// is read from the shop then (#384): at most missingOrderFetches a minute
// per shop, one a minute per order number, waiting missingOrderWait at
// most (the shop's server gives up after 8 seconds).
const (
	missingOrderFetches = 20
	missingOrderWait    = 4 * time.Second
)

// buildFileStores selects the file stores per cfg.StorageDriver: Public
// for what anyone may see by URL (product media, theme assets, email
// images), Private for business documents, read back only through
// authenticated routes. Kept out of the handler packages so they depend on
// the domain ports only.
func buildFileStores(cfg config.Config) storage.Stores {
	s, err := storage.FromConfig(cfg)
	if err != nil {
		log.Fatalf("%v", err)
	}
	return s
}

func main() {
	cfg := config.Load()

	db, err := db.Open(cfg.DBDsn, 20)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}

	// The webhook-ingestion hot path (see infrastructure/handlers/webhooks)
	// publishes to JetStream synchronously in-request -- unlike every other
	// domain event in this app, which goes through the transactional
	// outbox and cmd/relay. RetryOnFailedConnect+MaxReconnects(-1): if
	// NATS/JetStream is down at startup or drops mid-run, Connect returns
	// immediately and the client keeps retrying in the background, so the
	// API stays up (individual webhook publishes fail over to the DB
	// fallback table -- see application/webhooks.ReceiveWebhookUseCase --
	// rather than the whole process crash-looping).
	nc, err := nats.Connect(cfg.NatsURL,
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		log.Fatalf("nats connect: %v", err)
	}
	defer nc.Drain()
	js, err := nc.JetStream()
	if err != nil {
		log.Fatalf("jetstream: %v", err)
	}
	if err := publishers.EnsureWebhookStream(js); err != nil {
		log.Fatalf("jetstream: %v", err)
	}

	jsAPI, err := jetstream.New(nc)
	if err != nil {
		log.Fatalf("deadletters: jetstream: %v", err)
	}
	r := newRouter(cfg, db, nc, js, jsAPI, middleware.NewGroupPermissions(db))

	addr := fmt.Sprintf(":%s", cfg.HTTPPort)
	log.Printf("api listening on %s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("run: %v", err)
	}
}
