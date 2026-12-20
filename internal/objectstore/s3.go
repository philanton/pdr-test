// Package objectstore adapts S3-compatible object reads to an SDK-free boundary.
package objectstore

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/philanton/pdr-test/internal/app"
)

var ErrNotFound = app.ErrObjectNotFound

type Object = app.Object
type Options struct {
	Endpoint     string
	UsePathStyle bool
}
type Store struct {
	client *s3.Client
	bucket string
}

// New accepts caller-configured SDK credentials/region/HTTP client. No default
// credential discovery, network access or cloud credentials are required here.
// Only startup uses SDK configuration types; consumers see Object and Get.
func New(config aws.Config, bucket string, options Options) (*Store, error) {
	if bucket == "" || config.Region == "" {
		return nil, fmt.Errorf("object storage: supply bucket and region")
	}
	if options.Endpoint != "" {
		u, err := url.Parse(options.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("object storage endpoint: supply an http(s) URL without credentials, query or fragment")
		}
	}
	client := s3.NewFromConfig(config, func(o *s3.Options) {
		o.UsePathStyle = options.UsePathStyle
		if options.Endpoint != "" {
			o.BaseEndpoint = aws.String(options.Endpoint)
		}
	})
	return &Store{client: client, bucket: bucket}, nil
}

// Get streams an allowlisted catalog key supplied by the application; HTTP must
// never supply bucket names or arbitrary object keys. The caller closes Body.
func (s *Store) Get(ctx context.Context, key string) (Object, error) {
	if key == "" {
		return Object{}, ErrNotFound
	}
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		var missing *types.NoSuchKey
		var coded interface{ ErrorCode() string }
		if errors.As(err, &missing) || (errors.As(err, &coded) && (coded.ErrorCode() == "NoSuchKey" || coded.ErrorCode() == "NotFound")) {
			return Object{}, ErrNotFound
		}
		return Object{}, fmt.Errorf("read catalog object: %w", err)
	}
	if result.Body == nil {
		return Object{}, fmt.Errorf("read catalog object: missing response body")
	}
	size := int64(-1)
	if result.ContentLength != nil {
		size = *result.ContentLength
	}
	return Object{Body: result.Body, Size: size}, nil
}
