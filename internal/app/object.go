package app

import (
	"errors"
	"io"
)

// Object is the application-owned outbound storage value. Adapters supply a
// stream; consumers close it. It contains no SDK response, URL or credentials.
type Object struct {
	Body io.ReadCloser
	Size int64
}

// Image carries an authorized raster stream without catalog/storage internals.
type Image struct {
	Object
	ContentType string
}

var ErrObjectNotFound = errors.New("object not found")
