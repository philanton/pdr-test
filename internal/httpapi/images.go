package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// The reader owns catalog authorization. Transport accepts only an image UUID,
// never a bucket/key/URL, and streams the resulting safe raster response.
func (h *handler) image(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "image_id")
	if !ok {
		return
	}
	if h.services.Images == nil {
		writeError(w, 503, "Зображення тимчасово недоступне.", nil)
		return
	}
	image, err := h.services.Images.OpenImage(r.Context(), credential(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if image.Body == nil {
		h.fail(w, r, fmt.Errorf("catalog image has no stream"))
		return
	}
	reported := false
	defer func() {
		if err := image.Body.Close(); err != nil && !reported && r.Context().Err() == nil {
			h.services.ReportError(r.Context(), err)
		}
	}()
	if image.ContentType != "image/png" && image.ContentType != "image/jpeg" {
		h.fail(w, r, fmt.Errorf("unsupported catalog image type"))
		reported = true
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Type", image.ContentType)
	if image.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(image.Size, 10))
	}
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, image.Body); err != nil {
		if r.Context().Err() == nil {
			h.services.ReportError(r.Context(), err)
			reported = true
		}
		// Headers/body may already be committed. Close the response rather than
		// appending a JSON error or treating truncated image bytes as complete.
		panic(http.ErrAbortHandler)
	}
}
