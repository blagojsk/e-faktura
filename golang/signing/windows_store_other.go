//go:build !windows

package signing

func openWindowsStore() ([]storeEntry, func(), error) {
	return nil, nil, windowsUnavailable()
}
