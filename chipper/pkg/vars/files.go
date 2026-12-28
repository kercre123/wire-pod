package vars

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func unmarshalOrBackup(path string, data []byte, v any) error {
	err := json.Unmarshal(data, v)
	if err == nil {
		return nil
	}
	backup := path + ".corrupt"
	logger.Println("Failed to parse " + path + ", saving a copy to " + backup + ": " + err.Error())
	if werr := WriteFileAtomic(backup, data, 0600); werr != nil {
		logger.Println("Failed to save " + backup + ": " + werr.Error())
	}
	return err
}

func HostOnly(addr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return strings.Trim(strings.TrimSpace(addr), "[]")
	}
	return host
}
