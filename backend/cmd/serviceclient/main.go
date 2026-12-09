// Command serviceclient creates a machine client for the internal listener, or rotates its
// secret, and prints the new secret once. Machine clients exchange it for a 5-minute token at
// POST /internal/auth/token. Today the only one is the recommender:
//
//	go run ./cmd/serviceclient -name recommender -scopes recs.export
//
// Store the printed secret in the recommender's secrets (RECS_CLIENT_SECRET); it can't be shown
// again, because only its hash is kept. Running it again rotates the secret.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/dprince-03/techshop/backend/internal/platform/config"
	"github.com/dprince-03/techshop/backend/internal/platform/database"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/crypto"
)

// knownScopes are the scopes an internal route can require.
var knownScopes = map[string]bool{"recs.export": true}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,40}$`)

func main() {
	name := flag.String("name", "", "client name, e.g. recommender")
	scopes := flag.String("scopes", "", "comma-separated scopes, e.g. recs.export")
	flag.Parse()
	if !nameRe.MatchString(*name) {
		fail("serviceclient: -name must be 3-41 lowercase letters, digits, - or _")
	}
	var list []string
	for _, sc := range strings.Split(*scopes, ",") {
		if sc = strings.TrimSpace(sc); sc == "" {
			continue
		}
		if !knownScopes[sc] {
			fail("serviceclient: unknown scope " + sc)
		}
		list = append(list, sc)
	}
	if len(list) == 0 {
		fail("serviceclient: give at least one scope with -scopes")
	}
	cfg, err := config.Load()
	if err != nil {
		fail(err.Error())
	}
	ctx := context.Background()
	pool, err := database.NewPool(ctx, cfg)
	if err != nil {
		fail(err.Error())
	}
	defer pool.Close()
	secret := crypto.RandomToken(32)
	if err := store.New(pool).IdentityUpsertServiceClient(ctx, store.IdentityUpsertServiceClientParams{
		Name: *name, SecretHash: crypto.SHA256(secret), Scopes: list}); err != nil {
		fail(err.Error())
	}
	// The secret goes to stdout only, so it can be piped into a secrets manager.
	fmt.Println(secret)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
