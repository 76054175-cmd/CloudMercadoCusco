# PROYECTO DE ARQUITECTURA DE SOFTWARE

## 1. NOMBRE DE PROYECTO
**QhatuDigital Cusco** — Plataforma Web y Móvil Multi-Mercado con Consolidación de Pedidos y Despacho Inteligente.

> **Rama `aws-academico`:** demostración académica con **Amazon EC2 + Amazon S3** (AWS Academy).
> No se fusiona con `main`. Ver la [sección 12](#12-despliegue-en-aws-ec2--s3) y la guía [docs/aws-demo.md](docs/aws-demo.md).

---

## 2. INTEGRANTES DEL GRUPO
* **Rye Gabriel Gregory Paucar Quejia**
* **Luis Alberto Tecsi Huallpa**
* **Nelson Luis Pauccara Huillca**
* **Salome Celeste Ccahua Huamani**
* **Johan Robinho Quispe Juarez**

---

## 3. INTRODUCCIÓN (¿De qué trata y para qué sirve?)
* **¿De qué trata?**
  Es una plataforma digital que reúne en un solo lugar a los principales mercados de abastos
  del Cusco (Vinocanchón, Wanchaq, San Pedro, Ttio, Rosaspata y otros). Desde una pantalla
  inicial minimalista tipo burbuja, el ciudadano puede:
  * explorar los productos de varios puestos, vendedores y mercados;
  * comparar el precio del mismo producto entre puestos;
  * armar un único carrito para todos los mercados;
  * pagar con billetera digital o pagar al recoger, si el sistema lo habilita.

  Se construye con **SvelteKit**, **Tailwind CSS** y **Skeleton UI** como sitio estático, sobre
  un backend en **Go** basado en **PocketBase v0.41.1**. Está preparada para empaquetarse como
  app móvil con **Capacitor** en una versión futura.

* **¿Para qué sirve? (Problema que resuelve):**
  Evita el tiempo perdido, la congestión y el esfuerzo de caminar puesto por puesto en
  mercados muy grandes. Cuando el usuario confirma su compra:
  1. El sistema crea una orden por cada mercado y la divide por puesto.
  2. Cada vendedor recibe su parte y acepta o rechaza cada ítem. Los rechazados se reembolsan
     completos y siempre se respeta el precio pactado.
  3. Los vendedores alistan sus productos y los llevan al **Punto de Acopio Central** (la
     Puerta Principal del mercado).
  4. Allí el cliente, o un servicio de delivery (Rappi o la flota del mercado), recoge todo el
     pedido en un solo paso. Para eso muestra un comprobante digital con un **código QR de
     token único**.

  Además, los clientes califican a cada puesto con un cuestionario cerrado (calidad, peso
  exacto, higiene y rapidez), sin texto libre y por lo tanto libre de spam.

---

## 4. ARQUITECTURA

Es un **núcleo BaaS** (PocketBase usado como librería Go) rodeado de **microservicios
satélite sin estado**. El core es la única fuente de verdad: guarda todos los datos y aplica
las reglas de acceso. Los microservicios reciben los hechos que necesitan, deciden o
simulan una integración externa, y responden.

```mermaid
flowchart LR
    subgraph Cliente
        WEB["Web SvelteKit (SPA estática)<br/>Svelte 5 · Tailwind · Skeleton"]
    end

    subgraph Core["pb-core-service (un solo binario Go)"]
        PB["PocketBase v0.41.1<br/>REST · Auth · Realtime SSE · Archivos"]
        API["/api/qhatu/*<br/>checkout · pagos · QR · OTP"]
        DB[("SQLite<br/>pb_data")]
        PB --- DB
        API --- DB
    end

    subgraph MS["Microservicios Go (simulados en v1)"]
        AT["ms-auth-trust<br/>antifraude + OTP"]
        PQ["ms-payments-qr<br/>pagos y reembolsos"]
        LD["ms-logistics-dispatch<br/>cotización de envío"]
        RA["ms-ratings-aggregator<br/>reputación"]
    end

    WEB -- "HTTPS + SDK pocketbase" --> PB
    WEB -- "HTTPS (token de usuario)" --> API
    API -- "REST + X-Internal-Secret" --> AT
    API -- "REST + X-Internal-Secret" --> PQ
    API -- "REST + X-Internal-Secret" --> LD
    PQ -- "webhook de pago" --> API
```

**Decisiones principales:**

| Decisión | Motivo |
|---|---|
| PocketBase como **librería Go**, no como ejecutable | Permite agregar rutas, hooks y migraciones en Go. Todo el esquema y las reglas quedan versionados en el repositorio. |
| **Web embebida** en el binario del core | Producción es una sola imagen (~43 MB, distroless). La web y la API comparten origen, así que no hay CORS. |
| Frontend **estático** (adapter-static, SPA) | Es la misma build que luego se empaqueta con Capacitor para móvil. |
| Microservicios **sin estado** que deciden con los hechos enviados por el core | El core es la fuente de verdad. Cambiar el simulador por la integración real (Yape/Plin, SMS, Rappi) no toca el core. |
| Parámetros de negocio en la colección **`app_settings`** | Se ajustan desde el panel `/_/` sin volver a desplegar. |
| Precios **congelados en la orden** | Se respeta el precio pactado aunque el vendedor lo cambie después. |
| Todo en **Docker** | No hace falta instalar Go ni Node. `make dev` levanta todo el entorno. |

---

## 5. STACK TECNOLÓGICO

| Capa | Tecnología |
|---|---|
| Frontend | SvelteKit 3 · Svelte 5 (Runes) · Tailwind CSS 4 · Skeleton UI 5 · Vite 8 · SDK `pocketbase` 0.28 · `qrcode` |
| Core | Go 1.27 · PocketBase v0.41.1 (SQLite, auth, realtime SSE, archivos, cron, respaldos) |
| Microservicios | Go, solo biblioteca estándar (`net/http`), con el paquete compartido `backend/shared` (`httpx`, `msclient`, `qrtoken`) |
| Autenticación | Google OAuth2 para clientes, contraseña para personal, y login de demostración en la rama AWS |
| Infraestructura local | Docker Compose (`make dev`) |
| Producción | Imagen multi-etapa: Node, luego Go, luego `distroless/static` (nonroot) |
| Nube (rama académica) | Amazon EC2 (Amazon Linux 2023) · Amazon S3 · AWS SDK for Go v2 · Let's Encrypt (autocert de PocketBase) |
| CI | GitHub Actions (`go vet`, validación de `data/seed`, `svelte-check`, build de la web) |

---

## 6. MICROSERVICIOS

1. **Servicio Core de Catálogo, Usuarios y Sub-Órdenes (`pb-core-service` - PocketBase v0.41.1):**
   * Gestiona el catálogo público de mercados, puestos y productos, y la autenticación con Google OAuth2.
   * Divide cada orden global en sub-órdenes por puesto y las actualiza en tiempo real (SSE).
   * Administra las cuentas CMS de los vendedores.
2. **Microservicio de Identidad Móvil y Antifraude (`ms-auth-trust`):**
   * Evalúa la confiabilidad del comprador (`Trust Score`) para habilitar la modalidad de *"Pago en mercado"*.
   * Verifica el identificador del dispositivo para evitar compras falsas. En la web es un identificador generado en el navegador; en la futura app móvil será `Android_ID` / `iOS UUID` vía `@capacitor/device`.
   * Gestiona la validación por **SMS (OTP)**, obligatoria en la primera compra.
3. **Microservicio de Pagos y Firma de Comprobantes QR (`ms-payments-qr`):**
   * Procesa la validación de pagos con billeteras digitales.
   * Genera el comprobante digital con el **Código QR de Token Único**, que se valida en la puerta principal del mercado al entregar los productos al cliente o al repartidor.
4. **Microservicio de Despacho y Logística (`ms-logistics-dispatch`):**
   * Coordina la recepción de bolsas en el punto de acopio (Puerta Principal).
   * Integra los adaptadores de envío para el delivery propio de cada mercado y para plataformas externas (**Rappi**).
5. **Microservicio de Reputación y Métricas de Vendedores (`ms-ratings-aggregator`):**
   * Procesa las respuestas del cuestionario cerrado (sin texto libre) que se llena tras cada entrega exitosa.
   * Recalcula en tiempo real los indicadores de calidad, peso exacto y rapidez de cada puesto.

**Estado de la implementación:**

| Servicio | Puerto | Endpoints | Estado |
|---|---|---|---|
| `pb-core-service` | 8090 | `/api/collections/*` (PocketBase), `/api/qhatu/*` | ✅ Fases 1–3 |
| `ms-auth-trust` | 3001 | `POST /evaluate`, `POST /otp/send`, `POST /otp/verify` | ✅ Simulado; el OTP se guarda en memoria y no se envía SMS |
| `ms-payments-qr` | 3002 | `POST /payments`, `POST /payments/{id}/simulate`, `POST /refunds` | ✅ Simulado, con webhook al core |
| `ms-logistics-dispatch` | 3003 | `POST /quote` | 🟡 Cotización simulada de Rappi; el acopio llega en la Fase 4 |
| `ms-ratings-aggregator` | 3004 | `GET /health` | ⏳ Fase 5 |

El core llama a los microservicios con el cliente `msclient`, y todas las llamadas internas
llevan la cabecera `X-Internal-Secret`. La firma del QR la hace el core con HMAC
(`shared/qrtoken`), así el token se valida sin consultar a otro servicio.

---

## 7. MODELO DE DATOS (colecciones de PocketBase)

```mermaid
erDiagram
    markets ||--o{ stalls : tiene
    stalls ||--o{ products : vende
    catalog_items ||--o{ products : "plantilla (nombre, foto)"
    users ||--o{ stalls : "dueño (vendor)"
    users ||--o{ orders : compra
    markets ||--o{ orders : "una por mercado"
    orders ||--|{ sub_orders : "una por puesto"
    stalls ||--o{ sub_orders : prepara
    orders ||--o{ refunds : genera
    users ||--o{ trust_events : historial
    sub_orders ||--o| vendor_ratings : califica
```

| Colección | Contenido |
|---|---|
| `users` (auth) | Rol (`customer`, `vendor`, `hub_operator`, `admin`), `trust_score`, `sms_verified`, teléfono, bloqueo y mercado asignado |
| `markets` | Mercado: horario, ubicación del punto de acopio, delivery propio con tarifa, ícono de burbuja |
| `stalls` | Puesto de un mercado y su dueño (vendor); el admin lo activa o desactiva |
| `catalog_items` | Catálogo maestro compartido (nombre e imagen por defecto, por ejemplo «Papa huayro») |
| `products` | Oferta de un puesto: precio, unidad (kg, unidad, atado…), stock y foto propia o del catálogo |
| `orders` | Orden por mercado: código corto del día (`VIN-001`), entrega, método y estado de pago, totales, hash del QR, `checkout_group_id` |
| `sub_orders` | Parte de la orden de cada puesto, con las líneas y su precio congelado |
| `refunds` | Reembolsos por ítem rechazado, puesto que rechaza, cancelación o tiempo agotado |
| `trust_events` | Historial de cambios del trust score |
| `device_registry` | Hash del dispositivo, usuarios que lo usaron y lista negra |
| `daily_counters` | Contador para los códigos cortos diarios por mercado |
| `vendor_ratings`, `vendor_settlements` | Calificaciones (Fase 5) y liquidaciones a vendedores |
| `app_settings` | Parámetros de negocio editables: trust, OTP, montos, tiempos, pedido mínimo, tarifa de Rappi, etc. |

Las **reglas de acceso** de cada colección están escritas en Go
([1794000000_qhatu_schema.go](backend/core/migrations/1794000000_qhatu_schema.go)):
* El cliente solo ve sus órdenes.
* El vendedor ve las sub-órdenes de su puesto.
* El operador de acopio ve las órdenes de su mercado.
* El administrador ve todo.

Los **datos iniciales** viven en `data/seed/` como JSON e imágenes. Se cargan al iniciar, y
`make seed-export` vuelca a ese formato lo que se cargue en el panel.

---

## 8. FLUJO DE COMPRA (Fases 2 y 3)

```mermaid
sequenceDiagram
    actor C as Cliente
    participant W as Web
    participant Core as pb-core-service
    participant T as ms-auth-trust
    participant P as ms-payments-qr

    C->>W: Elige mercado, filtra y compara puestos
    W->>Core: Lee markets / stalls / products (API PocketBase)
    C->>W: Agrega al carrito (localStorage, varios mercados)
    C->>W: "Ir a pagar"
    W-->>C: Login (Google o demo), solo en este momento
    W->>Core: POST /checkout/preview (+ X-Device-Id)
    Core->>T: /evaluate (score, dispositivo, montos, órdenes abiertas)
    T-->>Core: allowed / needs_otp / razones
    Core-->>W: Cotización por mercado, opciones de entrega y pago
    opt Pago en mercado sin SMS verificado
        W->>Core: /otp/send y /otp/verify
        Core->>T: OTP
    end
    W->>Core: POST /checkout
    Core->>Core: Transacción: orders + sub_orders, precios congelados
    alt Billetera digital
        Core->>P: POST /payments
        C->>W: Aprobar / Rechazar (simulador Yape/Plin)
        W->>Core: /payments/{grupo}/simulate
        Core->>P: simulate
        P->>Core: webhook /internal/payments
        Core->>Core: paid → preparing_in_stalls
    else Pago en mercado
        Core->>Core: preparing_in_stalls (cobro al recoger)
    end
    W->>Core: GET /orders/{id}/qr
    Core-->>W: Token HMAC (válido 72 h)
    W-->>C: Comprobante con QR y código corto
```

**Estados de una orden:** `created`, luego `preparing_in_stalls`, `ready_at_main_gate`,
`dispatched` y `completed`. Las salidas alternativas son `cancelled` y `no_show`.
* El cliente puede **cancelar** mientras ningún puesto haya empezado a preparar. Si ya había
  pagado, se le reembolsa el total.
* Una cancelación tardía resta puntos de confianza.

**Reglas del checkout:**
* Pedido mínimo por mercado (`min_order_amount`).
* Solo dentro del horario del mercado.
* Entrega posible en la puerta principal, con el delivery del mercado o con Rappi (cotizado
  por `ms-logistics-dispatch`).

---

## 9. SEGURIDAD Y ANTIFRAUDE

**Login perezoso.** Se navega y se arma el carrito sin cuenta; solo se pide iniciar sesión
al pagar.

**Pago en mercado (sin pagar por adelantado).** `ms-auth-trust` lo habilita solo si se
cumplen todas estas condiciones:
* La entrega es en la puerta principal.
* La cuenta no está bloqueada.
* `trust_score ≥ pay_at_market_min_score` (80).
* El dispositivo no está en la lista negra.
* El dispositivo tiene como máximo `max_users_per_device` cuentas (3).
* El cliente tiene como máximo `pay_at_market_max_open_orders` órdenes abiertas (1).
* Cada orden suma como máximo `pay_at_market_max_amount` (S/ 150).
* El SMS está verificado; si no, se pide un OTP.

**Trust score.** Baja si el cliente cancela tarde (ya aplicado) o no recoge su pedido, y
sube con cada compra completada (ambos se aplican en la Fase 4, con el acopio). Por debajo de `trust_block_below` la cuenta se bloquea. Cada cambio queda en
`trust_events`.

**QR de recojo.**
* El token se firma con HMAC (`QR_SIGNING_SECRET`).
* En la base solo se guarda `sha256(token)`.
* Vence 72 h después de crear la orden y deja de valer si la orden se cancela.

**Dispositivo.** Se usa un UUID local del que solo viaja su SHA-256 (cabecera
`X-Device-Id`). Requiere contexto seguro (HTTPS) por `crypto.subtle`.

**Servicios internos.**
* Usan un secreto compartido (`X-Internal-Secret`).
* El webhook de pagos no acepta tokens de usuario.
* Los endpoints limitan el tamaño del cuerpo de cada petición.

**Secretos.** Se leen del entorno (`.env`, nunca en git). Los usuarios y el superusuario de
prueba se cargan solo con `APP_ENV=dev`.

---

## 10. API PROPIA DEL CORE (`/api/qhatu`)

| Método y ruta | Autenticación | Qué hace |
|---|---|---|
| `POST /checkout/preview` | cliente | Cotiza el carrito y evalúa si se habilita el pago en mercado |
| `POST /checkout` | cliente | Crea las órdenes y sub-órdenes en una sola transacción y, si corresponde, el cobro |
| `POST /otp/send`, `POST /otp/verify` | cliente | Verifica el celular por SMS simulado |
| `POST /payments/{grupo}/simulate` | cliente | Aprueba o rechaza el pago simulado |
| `GET /orders/{id}/qr` | dueño de la orden | Devuelve el token del QR de recojo |
| `POST /orders/{id}/cancel` | dueño de la orden | Cancela la orden y reembolsa si ya estaba pagada |
| `POST /internal/payments` | `X-Internal-Secret` | Webhook de `ms-payments-qr` |
| `GET /health` | — | Comprobación de salud |
| `GET /config`, `POST /demo/login` | — | Login de demostración (rama AWS, `QHATU_DEMO_LOGIN`) |
| `GET /aws/status`, `POST /aws/backup` | admin | Estado de EC2 y S3, y respaldo manual (rama AWS) |

Los errores siguen el formato `{ code, message, ... }` y el frontend los muestra con `ApiError`.

---

## 11. FRONTEND (rutas)

| Ruta | Pantalla |
|---|---|
| `/` | Selector de mercados tipo burbuja |
| `/mercado/[slug]` | Catálogo del mercado con buscador, filtros, comparación entre puestos y «mejor precio» |
| `/producto/[id]` | Detalle de un producto y sus otras ofertas |
| `/carrito` | Carrito multi-mercado agrupado por mercado |
| `/checkout` | Entrega, pago, verificación antifraude y OTP por mercado |
| `/pagar/[grupo]` | Simulador de billetera (Yape/Plin) |
| `/pedidos`, `/pedidos/[id]` | Mis pedidos y comprobante con QR, actualizado en tiempo real |
| `/admin/aws` | Panel de EC2 y S3 (rama AWS, solo admin) |

**Estado en el cliente:**
* El carrito y la sesión usan Svelte 5 Runes (`cart.svelte.ts`, `auth.svelte.ts`) y se
  guardan en `localStorage`.
* El acceso al identificador del dispositivo pasa por una capa intercambiable (`lib/device/`),
  con una implementación web y otra pensada para Capacitor.

---

## 12. DESPLIEGUE EN AWS (EC2 + S3)

> Solo en la rama `aws-academico`, como requisito académico (AWS Academy Learner Lab).
> La guía completa y el guion de la demostración están en [docs/aws-demo.md](docs/aws-demo.md).

```mermaid
flowchart LR
    PC["PC del equipo<br/>./deploy-aws.sh"] -- "1. build + docker save" --> S3R
    subgraph S3["Amazon S3 · qhatu-demo-&lt;cuenta&gt; (privado)"]
        S3R["releases/"]
        S3I["images/"]
        S3B["backups/"]
    end
    subgraph EC2["Amazon EC2 t3.medium · AL2023 · IP elástica"]
        BOOT["qhatu.service<br/>(en cada arranque)"]
        CORE["core :443 / :80<br/>(TLS Let's Encrypt)"]
        MSS["4 microservicios"]
        BOOT --> CORE
        BOOT --> MSS
    end
    S3R -- "2. descarga y docker load" --> BOOT
    CORE -- "fotos subidas en /_/" --> S3I
    CORE -- "respaldo diario 03:00 y manual" --> S3B
    U["Navegador"] -- "https://IP.sslip.io" --> CORE
```

| Servicio | Uso |
|---|---|
| **Amazon EC2** | Aloja todo el sistema en Docker Compose con IP elástica. Hay HTTPS gratuito con el autocert de PocketBase en `https://<ip>.sslip.io`, sin proxy. La instancia usa el rol `LabInstanceProfile`, así que no tiene claves (IMDSv2, hop limit 2). |
| **Amazon S3** | Tiene tres carpetas. `releases/` guarda las versiones de la app que el EC2 descarga al arrancar. `images/` recibe una copia automática de cada foto subida o cambiada en el panel. `backups/` guarda el respaldo zip de la base, diario y con un botón. |

**Comandos:** `./deploy-aws.sh up | update | status | down | destroy | logs | ssh`.
* Solo requiere Docker y las credenciales del laboratorio en `~/.aws/credentials`.
* El script crea el bucket, la IP elástica, el grupo de seguridad (80/443) y la instancia.
* La sesión del laboratorio dura unas 4 h. Al terminar, el EC2 se detiene pero no se borra.
* En la siguiente sesión basta con actualizar las credenciales y ejecutar `./deploy-aws.sh up`.

**Código propio de la rama:**
* [backend/core/awsdemo/](backend/core/awsdemo): cliente S3, copia de imágenes, respaldos,
  login de demostración y listener HTTP interno para los webhooks.
* [apps/web/src/routes/admin/aws/](apps/web/src/routes/admin/aws): panel.
* [deploy/aws/](deploy/aws) y [deploy-aws.sh](deploy-aws.sh): despliegue.

---

## 13. ALCANCE DE LA VERSIÓN 1
* Solo **aplicación web** (SvelteKit en modo SPA). La app móvil con Capacitor queda para la versión 2.
* Las integraciones externas (**pagos Yape/Plin, SMS y Rappi**) son **simuladas**, con la misma interfaz que tendrá la integración real.
* Los vendedores pagan el alquiler de su puesto en un sistema externo. En esta plataforma, el **administrador** los habilita o deshabilita.
* Los pagos de los clientes ingresan primero a la **cuenta central de cada mercado**, que luego liquida a cada vendedor según el reporte de ventas por puesto.
* Los parámetros de negocio (trust score, tiempos, montos) se configuran desde el panel de PocketBase para ajustarlos a mano.

---

## 14. CÓMO EJECUTAR EL PROYECTO
Solo se necesita **Git**, **Docker** (con Docker Compose) y **make**. No hace falta instalar Go ni Node.

```bash
git clone https://github.com/76054175-cmd/CloudMercadoCusco.git
cd CloudMercadoCusco
make dev
```

| URL | Qué es |
|---|---|
| http://localhost:5173 | Aplicación web (desarrollo, recarga en caliente) |
| http://localhost:8090/_/ | Panel de administración de PocketBase |

**Primera ejecución.** Carga automáticamente los mercados, puestos, productos y usuarios de
prueba desde `data/seed/`. Las credenciales de desarrollo están en `.env`, que se crea desde
`.env.example`.

**Comandos de make:**
* `make help` lista todos los comandos.
* `make check` ejecuta `go vet` y `svelte-check`.
* `make reset` reinicia la base de datos.
* `make seed-export` exporta lo cargado en el panel a `data/seed/`.

**Probar una compra (desarrollo):**
1. Agrega productos y pulsa *Ir a pagar*.
2. Entra con un usuario de demostración:
   * *Cliente con SMS verificado* (`cliente1`).
   * *Cliente sin SMS* (`cliente2`): te pedirá un código. En desarrollo se muestra en
     pantalla y es `OTP_FIXED_CODE`.
3. El pago con Yape/Plin es un simulador con botones **Aprobar** / **Rechazar**.

En desarrollo se ignora el horario de los mercados (`QHATU_DEV_IGNORE_HOURS`).

**Producción:** `make build` genera una imagen Docker de ~43 MB con un único binario Go que
sirve la web y la API.

---

## 15. ESTRUCTURA DEL REPOSITORIO
| Carpeta | Contenido |
|---|---|
| `apps/web/` | Frontend SvelteKit 3 (Svelte 5 Runes) + Tailwind CSS 4 + Skeleton UI 5, compilado como sitio estático |
| `backend/core/` | `pb-core-service`: PocketBase v0.41.1 como librería Go. `migrations/` (esquema y reglas), `hooks/`, `qhatu/` (checkout, pagos, QR, OTP), `seed/`, `settings/`, `web/` (web embebida) y `awsdemo/` (rama AWS) |
| `backend/ms-*/` | Microservicios Go (simulados en la v1) |
| `backend/shared/` | Paquetes comunes: `httpx`, `msclient`, `qrtoken` |
| `data/seed/` | Catálogo base, datos de prueba e imágenes, en JSON |
| `deploy/aws/`, `deploy-aws.sh` | Despliegue en AWS Academy (rama `aws-academico`) |
| `docs/` | Documentación adicional ([aws-demo.md](docs/aws-demo.md)) |

---

## 16. CÓMO COLABORAR
Todos los integrantes pueden subir **imágenes y datos** (mercados, puestos, productos)
editando `data/seed/`, y también código, mediante ramas y Pull Requests. La guía paso a paso
está en [CONTRIBUTING.md](CONTRIBUTING.md) y el formato de los datos en
[data/seed/README.md](data/seed/README.md).

---

## 17. ESTADO
- [x] **Fase 1:** cimientos, esquema PocketBase, datos de prueba y selector de mercados tipo burbuja.
- [x] **Fase 2:** catálogo con filtros y buscador, comparación entre puestos y carrito multi-mercado.
- [x] `make seed-export`: lo cargado en el panel `/_/` se pasa a `data/seed/` para subirlo al repo.
- [x] **Fase 3:** login con Google (y login de prueba), antifraude de pago en mercado con SMS, checkout por mercado, pago simulado y comprobante con QR.
- [x] **Rama `aws-academico`:** despliegue en Amazon EC2 + Amazon S3 con HTTPS, copia de imágenes, respaldos y panel `/admin/aws` (desplegado y verificado en el Learner Lab).
- [ ] Fase 4: módulo de vendedor, acopio en puerta y administración.
- [ ] Fase 5: calificaciones.
