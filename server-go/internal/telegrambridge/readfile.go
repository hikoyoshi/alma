package telegrambridge

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return data, nil
	}
	switch {
	case errors.Is(err, syscall.EISDIR):
		return nil, errors.New("EISDIR: illegal operation on a directory, read")
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("ENOENT: no such file or directory, open '" + path + "'")
	case errors.Is(err, fs.ErrPermission):
		return nil, errors.New("EACCES: permission denied, open '" + path + "'")
	case errors.Is(err, syscall.ENOTDIR):
		return nil, errors.New("ENOTDIR: not a directory, open '" + path + "'")
	}
	return nil, errors.New("UNKNOWN: unknown error, open '" + path + "'")
}
