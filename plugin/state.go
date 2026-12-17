package main

import (
	"context"
	"encoding/json"
	"errors"

	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
)

// The plug-in keeps a little private state in Silo (RuntimeHost instance
// state, encrypted by the host and never shown through any API):
//
//	silo-session  the Silo sign-in (tokens, account, profile)
//	badgarr-link  the sync link pairing collected from the website
//	badgarr-sync  the last sync's status, so it survives a restart
//	badgarr-scales  the artwork scale of each badge image it uploaded
const (
	siloSessionKey = "silo-session"
	pairedLinkKey  = "badgarr-link"
	syncStateKey   = "badgarr-sync"
	scalesKey      = "badgarr-scales"
)

// stateStore is the plugin's private storage.
type stateStore interface {
	Read(ctx context.Context, key string) ([]byte, bool, error)
	Write(ctx context.Context, key string, value []byte) error
}

// hostStore keeps state in Silo through RuntimeHost.
type hostStore struct{}

var errNoHost = errors.New("Silo has not connected the plug-in's storage yet; try again in a moment")

func (hostStore) Read(ctx context.Context, key string) ([]byte, bool, error) {
	host := sdkruntime.Host()
	if host == nil {
		return nil, false, errNoHost
	}
	return host.ReadInstanceState(ctx, key)
}

func (hostStore) Write(ctx context.Context, key string, value []byte) error {
	host := sdkruntime.Host()
	if host == nil {
		return errNoHost
	}
	return host.WriteInstanceState(ctx, key, value)
}

// readJSON decodes key into v. found is false when nothing (or an emptied
// value) is stored; instance state has no delete, so forgetting writes {}.
func readJSON(ctx context.Context, store stateStore, key string, v any) (found bool, err error) {
	data, ok, err := store.Read(ctx, key)
	if err != nil || !ok || len(data) == 0 {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, nil // unreadable: start over
	}
	return true, nil
}

func writeJSON(ctx context.Context, store stateStore, key string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return store.Write(ctx, key, data)
}

// forget empties key.
func forget(ctx context.Context, store stateStore, key string) error {
	return store.Write(ctx, key, []byte("{}"))
}
