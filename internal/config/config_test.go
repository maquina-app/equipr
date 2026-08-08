package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/maquina-app/equipr/internal/model"
)

func TestSourcesStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sources.json")
	store := NewSourcesStore(path)

	if list, err := store.Load(); err != nil || list != nil {
		t.Fatalf("empty load = %v, %v", list, err)
	}

	src := &model.Source{
		ID:       "test",
		Type:     model.SourceTypeMarketplace,
		Origin:   "https://example.com/test",
		LocalDir: "/tmp/test",
		Plugins: []*model.Plugin{{
			SourceID:  "test",
			Name:      "alpha",
			Version:   "1.0.0",
			SourceDir: "alpha",
		}},
		AddedAt: time.Now(),
	}
	if err := store.Save([]*model.Source{src}); err != nil {
		t.Fatal(err)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "test" || got[0].Plugins[0].Name != "alpha" {
		t.Fatalf("round trip = %+v", got)
	}
}
