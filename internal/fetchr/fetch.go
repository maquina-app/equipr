// Fetch dispatch (spec §8): given a classified origin kind, fetch the source
// into dest. git sources are cloned (or pulled when dest already exists);
// npm and archive sources are fetched fresh (dest is reset on success).
package fetchr

import (
	"os"

	"github.com/maquina-app/equipr/internal/model"
)

// Fetch fetches origin (classified as kind) into dest and returns a fallback
// version identifier for the version cascade: the git HEAD SHA for git sources,
// a short content digest for archives, and "" for npm (whose version always
// comes from the package manifest).
func Fetch(kind model.OriginKind, origin, dest string) (string, error) {
	switch kind {
	case model.OriginNPM:
		return "", NpmPack(origin, dest)
	case model.OriginArchive:
		return ArchiveDownload(origin, dest)
	default: // git
		if _, err := os.Stat(dest); err == nil {
			return GitPull(dest)
		}
		return GitClone(origin, dest)
	}
}
