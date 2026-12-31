// Package qqavatar downloads a public avatar only when its owner explicitly
// configures or refreshes the avatar source. Profile reads use the local copy.
package qqavatar

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"time"
)

const (
	maxBytes = 512 << 10
	maxSide  = 256
)

var number = regexp.MustCompile(`^[1-9][0-9]{4,10}$`)

func Valid(qq string) bool { return number.MatchString(qq) }

type Client struct {
	http  *http.Client
	slots chan struct{}
}

func New() *Client {
	return &Client{
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		slots: make(chan struct{}, 4),
	}
}

// Fetch returns nil on any failure. In particular, do not expose an HTTP
// error containing the upstream query string to the caller or the log.
func (c *Client) Fetch(ctx context.Context, qq string) []byte {
	if !Valid(qq) {
		return nil
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://q1.qlogo.cn/g?b=qq&nk="+qq+"&s=100", nil)
	if err != nil {
		return nil
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBytes {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil
	}
	// Store only pixels, discarding metadata, extra frames and trailing bytes.
	pixels := image.NewNRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(pixels, pixels.Bounds(), img, img.Bounds().Min, draw.Src)
	var out bytes.Buffer
	if png.Encode(&out, pixels) != nil || out.Len() > maxBytes {
		return nil
	}
	return out.Bytes()
}
