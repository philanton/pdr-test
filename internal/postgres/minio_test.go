package postgres_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/philanton/pdr-test/internal/objectstore"
)

// Optional adapter verification, separate from Compose/runtime or seed wiring.
// Test setup creates only its unique bucket and two synthetic raster objects.
func configureMinIO(t *testing.T, objects *imageObjects) {
	t.Helper()
	endpoint := os.Getenv("PDR_MINIO_TEST_ENDPOINT")
	if endpoint == "" {
		return
	}
	access, secret := os.Getenv("PDR_MINIO_TEST_ACCESS_KEY"), os.Getenv("PDR_MINIO_TEST_SECRET_KEY")
	if access == "" || secret == "" {
		t.Fatal("MinIO tests require explicit disposable credentials")
	}
	cfg := aws.Config{Region: "us-east-1", Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: access, SecretAccessKey: secret}, nil
	})}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(endpoint); o.UsePathStyle = true })
	bucket := "pdr-http-" + strings.ToLower(rand.Text())
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}
	keys := []string{"synthetic/pinned", "synthetic/unpinned"}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, key := range keys {
			if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
				t.Errorf("delete test image: %v", err)
			}
		}
		if _, err := client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)}); err != nil {
			t.Errorf("delete test bucket: %v", err)
		}
	})
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(raster.Bytes()), ContentType: aws.String("image/png")}); err != nil {
			t.Fatal(err)
		}
	}
	store, err := objectstore.New(cfg, bucket, objectstore.Options{Endpoint: endpoint, UsePathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	objects.read = store.Get
	objects.payload = raster.String()
	t.Log("Using real MinIO for public HTTP image bytes, authorization and missing-object checks")
}
