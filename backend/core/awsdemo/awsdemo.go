package awsdemo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Colecciones cuyas imágenes se copian a S3 (prefijo images/).
var imageFields = map[string][]string{
	"markets":       {"bubble_icon"},
	"catalog_items": {"default_image"},
	"products":      {"image"},
}

// Register agrega a la app:
//   - Copia a S3 de las imágenes que se suben (images/<colección>/<id>/<archivo>).
//   - Respaldo de la base a S3 (backups/), diario a las 03:00 (Lima) y manual.
//   - GET  /api/qhatu/aws/status  y  POST /api/qhatu/aws/backup  (solo admin).
//   - Login de demostración (ver demo.go).
func Register(app core.App) {
	store := NewStore()
	registerDemoLogin(app)
	registerInternalHTTP(app)

	if store.Enabled() {
		for col := range imageFields {
			app.OnRecordAfterCreateSuccess(col).BindFunc(func(e *core.RecordEvent) error {
				mirrorImages(e.App, store, e.Record, false)
				return e.Next()
			})
			app.OnRecordAfterUpdateSuccess(col).BindFunc(func(e *core.RecordEvent) error {
				mirrorImages(e.App, store, e.Record, true)
				return e.Next()
			})
		}
		app.Cron().MustAdd("qhatu_s3_backup", "0 8 * * *", func() { // 08:00 UTC = 03:00 Lima
			if _, err := backupToS3(context.Background(), app, store); err != nil {
				app.Logger().Error("respaldo diario a S3 falló", "error", err)
			}
		})
	}

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.GET("/api/qhatu/aws/status", func(e *core.RequestEvent) error {
			if !isAdmin(e) {
				return e.ForbiddenError("Solo administradores.", nil)
			}
			return e.JSON(http.StatusOK, status(e.Request.Context(), store))
		}).Bind(apis.RequireAuth())

		se.Router.POST("/api/qhatu/aws/backup", func(e *core.RequestEvent) error {
			if !isAdmin(e) {
				return e.ForbiddenError("Solo administradores.", nil)
			}
			ctx, cancel := context.WithTimeout(e.Request.Context(), 2*time.Minute)
			defer cancel()
			obj, err := backupToS3(ctx, e.App, store)
			if err != nil {
				e.App.Logger().Error("respaldo manual a S3 falló", "error", err)
				return e.JSON(http.StatusBadGateway, map[string]any{"code": "backup_failed", "message": err.Error()})
			}
			return e.JSON(http.StatusOK, obj)
		}).Bind(apis.RequireAuth())
		return se.Next()
	})

	if store.Enabled() {
		app.Logger().Info("S3 activado", "bucket", store.Bucket, "region", store.Region)
	}
}

// registerInternalHTTP: con HTTPS activo, el puerto HTTP de PocketBase solo redirige a
// https://, y los webhooks de los microservicios (red interna de docker) no tienen
// certificado. QHATU_INTERNAL_HTTP (p. ej. 0.0.0.0:8091) abre un listener HTTP plano
// con el mismo router; no se publica fuera del EC2 y los webhooks igual exigen
// X-Internal-Secret.
func registerInternalHTTP(app core.App) {
	addr := os.Getenv("QHATU_INTERNAL_HTTP")
	if addr == "" {
		return
	}
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := se.Next(); err != nil { // al volver, el router ya está construido
			return err
		}
		srv := &http.Server{Addr: addr, Handler: se.Server.Handler, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				app.Logger().Error("listener interno falló", "addr", addr, "error", err)
			}
		}()
		app.Logger().Info("listener HTTP interno", "addr", addr)
		return nil
	})
}

func isAdmin(e *core.RequestEvent) bool {
	if e.HasSuperuserAuth() {
		return true
	}
	return e.Auth != nil && e.Auth.Collection().Name == "users" && e.Auth.GetString("role") == "admin"
}

// mirrorImages sube en segundo plano las imágenes del registro. En una edición
// (onlyChanged) sube solo las que cambiaron, no en cada cambio de precio o stock.
func mirrorImages(app core.App, store *Store, rec *core.Record, onlyChanged bool) {
	fields := imageFields[rec.Collection().Name]
	var files []string
	for _, f := range fields {
		name := rec.GetString(f)
		if name == "" || (onlyChanged && rec.Original().GetString(f) == name) {
			continue
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return
	}
	base := rec.BaseFilesPath()
	collection, id := rec.Collection().Name, rec.Id
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		fsys, err := app.NewFilesystem()
		if err != nil {
			app.Logger().Error("S3: no se pudo abrir el almacenamiento local", "error", err)
			return
		}
		defer fsys.Close()
		for _, name := range files {
			r, err := fsys.GetReader(base + "/" + name)
			if err != nil {
				app.Logger().Error("S3: no se pudo leer la imagen", "file", name, "error", err)
				continue
			}
			data, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				continue
			}
			key := path.Join("images", collection, id, name)
			if err := store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), contentType(name)); err != nil {
				app.Logger().Error("S3: subida de imagen falló", "key", key, "error", err)
				continue
			}
			app.Logger().Info("S3: imagen copiada", "key", key, "bytes", len(data))
		}
	}()
}

func contentType(name string) string {
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(name))); t != "" {
		return t
	}
	return "application/octet-stream"
}

// backupToS3 crea un respaldo zip de pb_data con PocketBase y lo sube a backups/.
func backupToS3(ctx context.Context, app core.App, store *Store) (Object, error) {
	if !store.Enabled() {
		return Object{}, ErrDisabled
	}
	name := fmt.Sprintf("qhatu_%s.zip", time.Now().UTC().Format("20060102_150405"))
	if err := app.CreateBackup(ctx, name); err != nil {
		return Object{}, fmt.Errorf("crear respaldo: %w", err)
	}
	fsys, err := app.NewBackupsFilesystem()
	if err != nil {
		return Object{}, err
	}
	defer fsys.Close()
	defer fsys.Delete(name) // la copia buena queda en S3

	r, err := fsys.GetReader(name)
	if err != nil {
		return Object{}, err
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		return Object{}, err
	}
	key := "backups/" + name
	if err := store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), "application/zip"); err != nil {
		return Object{}, fmt.Errorf("subir a S3: %w", err)
	}
	app.Logger().Info("S3: respaldo subido", "key", key, "bytes", len(data))
	return Object{Key: key, Size: int64(len(data)), LastModified: time.Now()}, nil
}

type section struct {
	Total   int      `json:"total"`
	Objects []Object `json:"objects"`
	Error   string   `json:"error,omitempty"`
}

func status(ctx context.Context, store *Store) map[string]any {
	out := map[string]any{
		"enabled":  store.Enabled(),
		"bucket":   store.Bucket,
		"region":   store.Region,
		"instance": instanceInfo(),
	}
	if !store.Enabled() {
		return out
	}
	for _, p := range []string{"images/", "backups/", "releases/"} {
		objs, total, err := store.List(ctx, p, 8)
		s := section{Total: total, Objects: objs}
		if err != nil {
			s.Error = err.Error()
		}
		if s.Objects == nil {
			s.Objects = []Object{}
		}
		out[strings.TrimSuffix(p, "/")] = s
	}
	return out
}

// instanceInfo lee el id y la zona del EC2 desde el entorno (los define deploy-aws.sh).
func instanceInfo() map[string]string {
	return map[string]string{
		"id":       os.Getenv("QHATU_EC2_INSTANCE_ID"),
		"type":     os.Getenv("QHATU_EC2_INSTANCE_TYPE"),
		"zone":     os.Getenv("QHATU_EC2_ZONE"),
		"public":   os.Getenv("QHATU_PUBLIC_URL"),
		"released": os.Getenv("QHATU_RELEASE"),
	}
}
