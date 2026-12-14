//go:build !windows

package runtime

import "os"

func createPrivateRoot(path string) error { return os.MkdirAll(path, 0o700) }

func privatePath(_ string, info os.FileInfo) bool {
	return info.Mode().Perm()&0o077 == 0 && directoryOwnedByCurrentUser(info)
}
