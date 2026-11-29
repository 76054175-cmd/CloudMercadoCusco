// Package awsdemo integra Amazon S3 con fines académicos (rama aws-academico).
//
// No forma parte del plan general del proyecto. Usa la cadena de credenciales por
// defecto del SDK de AWS: en EC2 toma el rol del laboratorio (LabInstanceProfile),
// por lo que no hay claves en el código ni en la configuración.
//
// Variables:
//
//	QHATU_S3_BUCKET   bucket (vacío = S3 desactivado)
//	AWS_REGION        región del bucket (por defecto us-east-1)
package awsdemo

import (
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// ErrDisabled indica que QHATU_S3_BUCKET no está definido.
var ErrDisabled = errors.New("S3 desactivado: define QHATU_S3_BUCKET")

// Object es un objeto listado del bucket.
type Object struct {
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
}

// Store envuelve el cliente de S3 de un bucket.
type Store struct {
	Bucket string
	Region string

	once   sync.Once
	client *s3.Client
	err    error
}

// NewStore lee la configuración del entorno. Devuelve un Store desactivado si no hay bucket.
func NewStore() *Store {
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = "us-east-1"
	}
	return &Store{Bucket: os.Getenv("QHATU_S3_BUCKET"), Region: region}
}

// Enabled indica si hay un bucket configurado.
func (s *Store) Enabled() bool { return s != nil && s.Bucket != "" }

func (s *Store) get(ctx context.Context) (*s3.Client, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	s.once.Do(func() {
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(s.Region))
		if err != nil {
			s.err = err
			return
		}
		s.client = s3.NewFromConfig(cfg)
	})
	return s.client, s.err
}

// Put sube body a key.
func (s *Store) Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	c, err := s.get(ctx)
	if err != nil {
		return err
	}
	_, err = c.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.Bucket),
		Key:           aws.String(key),
		Body:          body,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String(contentType),
	})
	return err
}

// List devuelve los objetos más recientes bajo prefix (máx. limit) y el total encontrado.
func (s *Store) List(ctx context.Context, prefix string, limit int) ([]Object, int, error) {
	c, err := s.get(ctx)
	if err != nil {
		return nil, 0, err
	}
	var all []Object
	p := s3.NewListObjectsV2Paginator(c, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.Bucket),
		Prefix: aws.String(prefix),
	})
	for p.HasMorePages() && len(all) < 5000 {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, 0, err
		}
		for _, o := range page.Contents {
			all = append(all, Object{
				Key:          aws.ToString(o.Key),
				Size:         aws.ToInt64(o.Size),
				LastModified: aws.ToTime(o.LastModified),
			})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].LastModified.After(all[j].LastModified) })
	total := len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	return all, total, nil
}
