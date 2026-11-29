package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/treatment-plus/treatment-plus-be/internal/media/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Store persists media assets in an S3-compatible bucket (such as Railway Storage Buckets).
type Store struct {
	client *s3.Client
	bucket string
}

// New creates an S3-backed media store from config.Object.
func New(cfg config.Object) (*Store, error) {
	return NewWithHTTPClient(cfg, nil)
}

// NewWithHTTPClient creates an S3-backed media store using an optional custom HTTP client.
func NewWithHTTPClient(cfg config.Object, httpClient *http.Client) (*Store, error) {
	if !cfg.Enabled() {
		return nil, fmt.Errorf("media/s3: bucket is required")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("media/s3: endpoint is required")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "auto"
	}

	opts := s3.Options{
		Region:                     region,
		BaseEndpoint:               aws.String(cfg.Endpoint),
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle:               cfg.PathStyle,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if httpClient != nil {
		opts.HTTPClient = httpClient
	}

	return &Store{
		client: s3.New(opts),
		bucket: cfg.Bucket,
	}, nil
}

func (s *Store) SaveAsset(ctx context.Context, asset domain.Asset) error {
	if err := asset.Validate(); err != nil {
		return err
	}
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != asset.WorkspaceID.String() {
		return errx.ErrForbidden
	}
	if !strings.HasPrefix(asset.Key, asset.WorkspaceID.String()+"/") || strings.Contains(asset.Key, "..") {
		return errx.ErrForbidden
	}

	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(asset.Key),
		Body:          bytes.NewReader(asset.Bytes),
		ContentType:   aws.String(asset.ContentType),
		ContentLength: aws.Int64(int64(len(asset.Bytes))),
		CacheControl:  aws.String("public, max-age=31536000, immutable"),
		Metadata: map[string]string{
			"workspace_id": asset.WorkspaceID.String(),
			"asset_id":     asset.ID.String(),
			"kind":         asset.Kind.String(),
		},
	})
	if err != nil {
		return fmt.Errorf("media/s3: put %s: %w", asset.Key, err)
	}
	return nil
}

func (s *Store) GetAsset(ctx context.Context, workspaceID id.ID, key string) (domain.Asset, error) {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return domain.Asset{}, errx.ErrNotFound
	}
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if key == "" || !strings.HasPrefix(key, workspaceID.String()+"/") || strings.Contains(key, "..") {
		return domain.Asset{}, errx.ErrNotFound
	}

	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return domain.Asset{}, errx.ErrNotFound
		}
		return domain.Asset{}, fmt.Errorf("media/s3: get %s: %w", key, err)
	}
	defer out.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(out.Body, domain.MaxBytes+1))
	if err != nil {
		return domain.Asset{}, fmt.Errorf("media/s3: read %s: %w", key, err)
	}
	if len(raw) > domain.MaxBytes {
		return domain.Asset{}, errx.New("media_too_large", "stored image exceeds max size", errx.ErrInvalid)
	}

	ct := aws.ToString(out.ContentType)
	if ct == "" || ct == "application/octet-stream" {
		ct = domain.DetectImage(raw)
	}

	asset := domain.Asset{
		WorkspaceID: workspaceID,
		Key:         key,
		Kind:        parseKind(out.Metadata["kind"], key),
		ContentType: ct,
		Bytes:       raw,
	}
	if rawID := out.Metadata["asset_id"]; rawID != "" {
		if parsed, err := id.Parse(rawID); err == nil {
			asset.ID = parsed
		}
	}
	return asset, nil
}

func (s *Store) DeleteAsset(ctx context.Context, workspaceID id.ID, key string) error {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return errx.ErrForbidden
	}
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if key == "" || !strings.HasPrefix(key, workspaceID.String()+"/") || strings.Contains(key, "..") {
		return errx.ErrForbidden
	}

	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("media/s3: delete %s: %w", key, err)
	}
	return nil
}

func parseKind(metaKind, key string) domain.Kind {
	if metaKind != "" {
		if k, err := domain.ParseKind(metaKind); err == nil {
			return k
		}
	}
	parts := strings.Split(key, "/")
	if len(parts) >= 2 {
		if k, err := domain.ParseKind(parts[1]); err == nil {
			return k
		}
	}
	return domain.KindOther
}

func isNotFound(err error) bool {
	var noSuchKey *types.NoSuchKey
	if errors.As(err, &noSuchKey) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound", "404":
			return true
		}
	}
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound {
		return true
	}
	return false
}
