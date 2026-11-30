# Exposición: QhatuDigital Cusco en AWS

---

## CONSIGNA 1. Presentación del proyecto

### Problemática

En los grandes mercados de abastos del Cusco (Vinocanchón, Wanchaq, San Pedro, Ttio,
Rosaspata) comprar exige caminar puesto por puesto:

- se pierde tiempo y hay congestión;
- comparar precios entre puestos es difícil;
- cada mercado se compra por separado;
- los puestos no tienen un canal digital para recibir pedidos.

### Objetivo

Construir una plataforma web multi-mercado con tres metas:

1. Que el ciudadano **compre en varios mercados y puestos con un solo carrito**.
2. Que **recoja todo su pedido en un único punto**: la Puerta Principal o Punto de Acopio, o lo
   reciba por delivery.
3. Que lo haga con un **comprobante digital con QR de token único**.

### Funcionalidades principales (implementadas)

- **Selector de mercados tipo burbuja.**
- **Catálogo por mercado:** buscador, filtros, comparación del mismo producto entre puestos y
  marca de «mejor precio».
- **Carrito unificado multi-mercado.** Se arma sin crear cuenta.
- **Login perezoso:** solo se pide al momento de pagar.
- **Checkout por mercado:**
  - pedido mínimo;
  - horario del mercado;
  - entrega en la puerta principal, con el delivery del mercado o con Rappi (simulado).
- **Pagos:**
  - billetera digital, con un simulador de Yape/Plin que avisa al sistema mediante un webhook;
  - **pago en mercado**, habilitado solo si el cliente pasa el **antifraude**: trust score,
    huella del dispositivo, límites de monto y de órdenes, y verificación por **SMS (OTP)**.
- **Comprobante:**
  - código corto del día (por ejemplo `VIN-001`);
  - **QR firmado con HMAC**, válido 72 h;
  - estado de la orden en tiempo real;
  - cancelación con reembolso automático.

### Arquitectura actual

- **Núcleo `pb-core-service`:** PocketBase v0.41.1 usado como librería Go. Incluye base de
  datos SQLite, autenticación, API REST, tiempo real (SSE) y archivos. Trae la web embebida en
  **un solo binario**.
- **Cuatro microservicios Go**, simulados en la versión 1:
  - `ms-auth-trust`: antifraude y OTP;
  - `ms-payments-qr`: pagos y reembolsos;
  - `ms-logistics-dispatch`: cotización de envío;
  - `ms-ratings-aggregator`: reputación de los puestos.
- **Frontend:** SvelteKit con Svelte 5, Tailwind CSS 4 y Skeleton UI, compilado como sitio
  estático. Está preparado para empaquetarse como app móvil con Capacitor.
- **Docker:** todo corre en contenedores. En desarrollo basta `make dev`.

### Necesidad que buscamos resolver con AWS

Hasta ahora el sistema solo corría en la PC de cada integrante. Necesitábamos:

1. **Publicarlo en Internet** con una URL accesible desde cualquier celular y con **HTTPS**.
   La app lo exige: la huella del dispositivo usa `crypto.subtle`, que el navegador solo
   permite en un sitio seguro.
2. **Proteger los archivos y los datos fuera del servidor.** Las fotos de los productos y la
   base de datos no pueden perderse si el servidor falla.
3. **Desplegar versiones nuevas** de forma repetible, sin configurar el servidor a mano.

---

## CONSIGNA 2. Servicios AWS seleccionados

Usamos dos servicios disponibles en AWS Academy Learner Lab: **Amazon EC2** y **Amazon S3**.

### Amazon EC2 (Elastic Compute Cloud)

**Función dentro del proyecto.** Es el **servidor donde se aloja la aplicación completa**.

| Aspecto | Detalle |
|---|---|
| Instancia | `t3.medium` (2 vCPU, 4 GB) con Amazon Linux 2023 y un disco de 20 GB |
| Contenido | El core (web + API + base de datos) y los 4 microservicios, en Docker Compose |
| Dirección fija | Una **IP elástica**, que no cambia aunque la instancia se detenga |
| HTTPS | Certificado gratuito de **Let's Encrypt**, que PocketBase obtiene solo en `https://<ip>.sslip.io` |
| Grupo de seguridad | Solo abre los puertos 80 y 443 |
| Rol IAM | `LabInstanceProfile`: **la instancia no tiene claves guardadas** |

**Necesidad que resuelve.**
- Pone la plataforma **en línea 24/7** con una URL pública y segura (HTTPS). Así se puede
  probar desde cualquier celular, que es como la usaría un cliente real del mercado.
- Da un entorno idéntico al de desarrollo: son las mismas imágenes Docker, así que no hay
  sorpresas tipo «en mi PC sí funciona».
- Al reiniciarse, la instancia se configura sola y levanta la última versión.

### Amazon S3 (Simple Storage Service)

**Función dentro del proyecto.** Es el **almacenamiento de objetos durable** de la
plataforma. Usa un bucket privado `qhatu-demo-<cuenta>`, con todo acceso público bloqueado, y
tres carpetas:

| Carpeta | Qué guarda | Cuándo |
|---|---|---|
| `images/` | Copia de las **fotos de productos, mercados y catálogo** | Automáticamente, cada vez que se sube o cambia una foto en el panel de PocketBase |
| `backups/` | **Respaldo completo de la base de datos** (zip) | Todos los días a las 03:00 (hora de Lima), o al instante con un botón |
| `releases/` | **Versiones de la aplicación** (imágenes Docker y configuración) | Cada vez que desplegamos con `deploy-aws.sh` |

**Necesidad que resuelve.**
- **Durabilidad.** S3 está diseñado para una durabilidad de 99,999999999 %. Si el disco del
  EC2 falla o se borra la instancia, las fotos y la base siguen a salvo y se pueden restaurar.
- **Separar el cómputo del almacenamiento.** El servidor puede reemplazarse sin perder datos.
- **Despliegue sin acceso al código.** El repositorio es privado, así que el EC2 no clona
  nada: descarga de S3 la versión ya compilada.
- **Bajo costo:** se paga solo por lo almacenado, unos pocos MB en esta demo.

---

## CONSIGNA 3. Arquitectura e integración

### Diagrama

```mermaid
flowchart LR
    DEV["💻 PC del equipo<br/>./deploy-aws.sh"]
    USER["📱 Cliente / Admin<br/>navegador"]

    subgraph AWS["AWS Academy · us-east-1"]
        subgraph S3["🪣 Amazon S3 · bucket privado"]
            REL["releases/<br/>versiones de la app"]
            IMG["images/<br/>fotos"]
            BAK["backups/<br/>base de datos"]
        end

        subgraph EC2["🖥️ Amazon EC2 · t3.medium · IP elástica"]
            BOOT["qhatu.service<br/>(arranque)"]
            subgraph DOCKER["Docker Compose"]
                CORE["pb-core-service<br/>PocketBase + API + Web<br/>HTTPS :443"]
                MS["ms-auth-trust · ms-payments-qr<br/>ms-logistics-dispatch · ms-ratings"]
            end
            ROLE["Rol IAM<br/>LabInstanceProfile"]
        end
    end

    LE["🔒 Let's Encrypt"]

    DEV -- "1. compila y sube versión" --> REL
    DEV -- "2. crea/arranca la instancia (API de EC2)" --> EC2
    REL -- "3. descarga y docker load" --> BOOT
    BOOT --> DOCKER
    USER -- "HTTPS https://IP.sslip.io" --> CORE
    CORE <--> MS
    CORE -- "4. copia automática de fotos" --> IMG
    CORE -- "5. respaldo diario o manual" --> BAK
    ROLE -. "credenciales temporales" .-> CORE
    CORE -. "certificado TLS" .- LE
```

### Cómo funciona la integración

1. **Despliegue con un comando.** Desde la PC se ejecuta `./deploy-aws.sh up`, que usa las
   credenciales temporales del Learner Lab y hace lo siguiente:
   1. Crea el **bucket S3**, la **IP elástica**, el **grupo de seguridad** y la **instancia
      EC2**. No hay que crearlos a mano en la consola.
   2. Compila las imágenes Docker y las sube a `s3://…/releases/<versión>/`.
2. **Arranque del EC2.** En cada encendido, un servicio del sistema (`qhatu.service`):
   1. lee qué versión es la actual;
   2. la **descarga desde S3**;
   3. carga las imágenes y levanta los 5 contenedores.

   Para actualizar basta `./deploy-aws.sh update`, que sube la versión nueva y reinicia la
   instancia.
3. **HTTPS sin proxy.** PocketBase pide su propio certificado a Let's Encrypt para
   `34-202-187-97.sslip.io`. sslip.io es un DNS público que traduce ese nombre a la IP
   `34.202.187.97`, así que no hace falta comprar un dominio.
4. **La aplicación habla con S3 sin claves.**
   - El core usa el **AWS SDK for Go v2**.
   - Las credenciales salen del **rol IAM de la instancia** (`LabInstanceProfile`), que AWS
     entrega y rota solo a través del servicio de metadatos (IMDSv2).
   - No hay ninguna clave de AWS en el código ni en la configuración.
5. **Copia de imágenes.** Cuando alguien sube o cambia una foto en el panel `/_/`, un *hook*
   de PocketBase la copia en segundo plano a `images/<colección>/<id>/<archivo>`. Si solo
   cambia el precio o el stock, no se sube nada.
6. **Respaldos.** Una tarea programada (cron) crea cada día un zip de la base, lo sube a
   `backups/` y borra la copia local. El administrador también puede lanzarlo con un botón.
7. **Panel `/admin/aws`.** Es una pantalla de la app, solo para administradores, que muestra:
   - los datos de la instancia EC2 (id, tipo, zona y versión);
   - el contenido del bucket S3, leído en vivo.

---

## CONSIGNA 4. Demostración y resultados

### Guion de la demostración

| # | Acción | Qué se demuestra |
|---|---|---|
| 1 | Consola AWS → **EC2**: instancia `qhatu-demo` en ejecución, su IP elástica, el rol `LabInstanceProfile` y el grupo de seguridad con solo 80 y 443 | El servidor existe y está protegido |
| 2 | Abrir `https://34-202-187-97.sslip.io` en el navegador o el celular y mostrar el **candado** | La app está alojada en EC2 con HTTPS válido |
| 3 | Comprar como **«Cliente con SMS verificado»**: mercado → carrito → *Ir a pagar* → billetera → **Aprobar** | Todo el sistema funciona en la nube: core, microservicios y webhook de pago |
| 4 | Ver el **comprobante con QR** y el código corto (`VIN-001`) | Flujo completo de punta a punta |
| 5 | Salir y entrar como **«Administrador (panel AWS)»** → enlace **AWS** (`/admin/aws`) | La app muestra datos reales de su instancia EC2 y de su bucket S3 |
| 6 | Pulsar **«Respaldar base de datos ahora»** | Aparece `backups/qhatu_<fecha>.zip` en S3 |
| 7 | En `/_/`, entrar como superusuario, editar un producto y **subir una foto**. Luego actualizar `/admin/aws` | La foto aparece en `images/products/<id>/` |
| 8 | Consola AWS → **S3** → bucket `qhatu-demo-…` | Se ven los mismos objetos: `images/`, `backups/` y `releases/` |
| 9 | *(Opcional)* Hacer un cambio y ejecutar `./deploy-aws.sh update` | La versión nueva aparece en `releases/` y en el campo «Versión» del panel |

### Resultados obtenidos

**Despliegue y alojamiento**

- La plataforma completa (5 servicios) quedó **publicada en Internet con HTTPS**:
  `https://34-202-187-97.sslip.io`.
- El **despliegue se hace con un solo comando**:
  - la primera vez tarda unos 5 a 10 minutos, incluida la instalación de Docker en la
    instancia;
  - una actualización tarda pocos minutos;
  - cada versión pesa unos **24 MB** comprimida en S3.

**Almacenamiento en S3**

- Las **fotos se respaldan solas en S3** apenas se suben, sin intervención del administrador.
- El **respaldo de la base** (unos 72 KB con los datos de prueba) llega a S3 en segundos.
- Hay **historial de versiones** en `releases/`: se conservan las 3 últimas.

**Persistencia entre sesiones**

- Los datos, la IP y el certificado **sobreviven al cierre de la sesión** del laboratorio. Al
  volver, `./deploy-aws.sh up` reanuda todo con la misma URL.

### Beneficios

| Beneficio | Gracias a |
|---|---|
| **Disponibilidad pública y segura** (HTTPS) desde cualquier dispositivo | EC2 + IP elástica + Let's Encrypt |
| **Los datos no se pierden** aunque falle o se borre el servidor | S3 (respaldos e imágenes) |
| **Seguridad sin claves**: ninguna credencial en el código ni en el servidor | Rol IAM de la instancia (IMDSv2) |
| **Despliegues repetibles**, sin configurar el servidor a mano | `deploy-aws.sh` + releases en S3 + arranque automático |
| **Bajo costo** y uso dentro del presupuesto del Learner Lab | Una sola instancia `t3.medium` y pocos MB en S3; la instancia se apaga con `./deploy-aws.sh down` |
| **Base para crecer** | S3 puede servir las imágenes por CDN, y el EC2 puede escalarse o reemplazarse sin tocar los datos |

### Conclusión

Con **dos servicios de AWS** el proyecto pasó de correr solo en la PC de cada integrante a
ser una plataforma **pública, segura y respaldada**:
- **EC2** aloja la aplicación;
- **S3** guarda lo que no se puede perder: fotos, base de datos y versiones.

La integración no cambió la arquitectura del sistema. El core y los microservicios son los
mismos; AWS aporta la infraestructura donde corren y donde se guardan sus datos.
