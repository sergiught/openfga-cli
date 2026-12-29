package client

import (
	"context"
	"errors"
	"iter"

	openfga "github.com/sergiught/go-openfga/openfga"
)

// ErrNotOpenFGA is a list of stores that came back without one.
var ErrNotOpenFGA = errors.New("this address answers, but not like an OpenFGA server")

// AllStores is cl.Stores.All, failing on an answer that lacks the "stores" key.
// OpenFGA sends "stores": [] for a server with none, so such an answer is
// somebody else's JSON and not an empty server.
func AllStores(ctx context.Context, cl *openfga.Client) iter.Seq2[openfga.Store, error] {
	return func(yield func(openfga.Store, error) bool) {
		var opts openfga.ListStoresOptions
		for {
			page, err := cl.Stores.List(ctx, &opts)
			if err == nil && page.Stores == nil {
				err = ErrNotOpenFGA
			}
			if err != nil {
				yield(openfga.Store{}, err)
				return
			}
			for _, st := range page.Stores {
				if !yield(st, nil) {
					return
				}
			}
			if page.ContinuationToken == "" {
				return
			}
			opts.ContinuationToken = page.ContinuationToken
		}
	}
}
