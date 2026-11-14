package app

import (
	"io/fs"
	"net/http"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/webui"
)

func webuiHandler(fsys fs.FS) http.Handler {
	if fsys == nil {
		fsys = webui.Embedded()
	}
	return webui.New(fsys)
}
