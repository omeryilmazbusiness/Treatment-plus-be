package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/treatment-plus/treatment-plus-be/internal/output/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const maxPDFBytes = 50 << 20 // 50 MB safety cap

// Store persists generated plan PDFs in an S3-compatible bucket (such as Railway Storage Buckets).
type Store struct {
	client *s3.Client
	bucket string
}

// New creates an S3-backed PDF document store from config.Object.
func New(cfg config.Object) (*Store, error) {
	return NewWithHTTPClient(cfg, nil)
}

// NewWithHTTPClient creates an S3-backed PDF document store using an optional custom HTTP client.
func NewWithHTTPClient(cfg config.Object, httpClient *http.Client) (*Store, error) {
	if !cfg.Enabled() {
		return nil, fmt.Errorf("output/s3: bucket is required")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("output/s3: endpoint is required")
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

func objectKey(workspaceID, planID id.ID) string {
	return workspaceID.String() + "/pdfs/" + planID.String() + ".pdf"
}

func (s *Store) SaveDocument(ctx context.Context, doc domain.Document) error {
	if doc.WorkspaceID.IsZero() || doc.PlanID.IsZero() {
		return errx.New("invalid_id", "workspace and plan id required", errx.ErrInvalid)
	}
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != doc.WorkspaceID.String() {
		return errx.ErrForbidden
	}
	if len(doc.Bytes) == 0 {
		return errx.New("empty_pdf", "pdf bytes are required", errx.ErrInvalid)
	}
	ct := doc.ContentType
	if ct == "" {
		ct = domain.ContentTypePDF
	}
	key := objectKey(doc.WorkspaceID, doc.PlanID)

	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(doc.Bytes),
		ContentType:   aws.String(ct),
		ContentLength: aws.Int64(int64(len(doc.Bytes))),
		CacheControl:  aws.String("private, max-age=3600"),
		Metadata: map[string]string{
			"workspace_id": doc.WorkspaceID.String(),
			"plan_id":      doc.PlanID.String(),
			"page_count":   strconv.Itoa(doc.PageCount),
		},
	})
	if err != nil {
		return fmt.Errorf("output/s3: put %s: %w", key, err)
	}
	return nil
}

func (s *Store) GetDocument(ctx context.Context, workspaceID, planID id.ID) (domain.Document, error) {
	if workspaceID.IsZero() || planID.IsZero() {
		return domain.Document{}, errx.New("invalid_id", "workspace and plan id required", errx.ErrInvalid)
	}
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return domain.Document{}, errx.ErrNotFound
	}
	key := objectKey(workspaceID, planID)

	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return domain.Document{}, errx.ErrNotFound
		}
		return domain.Document{}, fmt.Errorf("output/s3: get %s: %w", key, err)
	}
	defer out.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(out.Body, maxPDFBytes+1))
	if err != nil {
		return domain.Document{}, fmt.Errorf("output/s3: read %s: %w", key, err)
	}
	if len(raw) > maxPDFBytes {
		return domain.Document{}, errx.New("pdf_too_large", "stored pdf exceeds max size", errx.ErrInvalid)
	}

	ct := aws.ToString(out.ContentType)
	if ct == "" {
		ct = domain.ContentTypePDF
	}
	pages, _ := strconv.Atoi(out.Metadata["page_count"])
	createdAt := time.Now().UTC()
	if out.LastModified != nil {
		createdAt = out.LastModified.UTC()
	}

	return domain.Document{
		PlanID:      planID,
		WorkspaceID: workspaceID,
		ContentType: ct,
		PageCount:   pages,
		Bytes:       raw,
		CreatedAt:   createdAt,
	}, nil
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

