package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// The reader owns catalog authorization. Transport accepts only an image UUID,
// never a bucket/key/URL, and streams the resulting safe raster response.
func (h *handler) image(c *gin.Context) {
	id, ok := pathID(c, "image_id")
	if !ok {
		return
	}
	if h.services.Images == nil {
		writeError(c, 503, "Image temporarily unavailable.", nil)
		return
	}
	image, err := h.services.Images.OpenImage(c.Request.Context(), credential(c.Request), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	if image.Body == nil {
		h.fail(c, fmt.Errorf("catalog image has no stream"))
		return
	}
	reported := false
	defer func() {
		if err := image.Body.Close(); err != nil && !reported && c.Request.Context().Err() == nil {
			h.services.ReportError(c.Request.Context(), err)
		}
	}()
	if image.ContentType != "image/png" && image.ContentType != "image/jpeg" {
		h.fail(c, fmt.Errorf("unsupported catalog image type"))
		reported = true
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Content-Type", image.ContentType)
	if image.Size >= 0 {
		c.Header("Content-Length", strconv.FormatInt(image.Size, 10))
	}
	if c.Request.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(c.Writer, image.Body); err != nil {
		if c.Request.Context().Err() == nil {
			h.services.ReportError(c.Request.Context(), err)
			reported = true
		}
		// Headers/body may already be committed. Close the response rather than
		// appending a JSON error or treating truncated image bytes as complete.
		panic(http.ErrAbortHandler)
	}
}
