# Demostración en AWS (rama `aws-academico`)

> Rama **solo académica**: muestra QhatuDigital funcionando con dos servicios de AWS
> (**Amazon EC2** y **Amazon S3**) en una cuenta de **AWS Academy Learner Lab**.
> No forma parte del plan general del proyecto y **no se fusiona con `main`**.

## Qué hace cada servicio

| Servicio | Uso en la demo |
|---|---|
| **Amazon EC2** | Una instancia `t3.medium` (Amazon Linux 2023) corre todo el sistema en Docker: el core (PocketBase + API + web) y los 4 microservicios. Tiene una IP elástica y HTTPS gratis con Let's Encrypt en `https://<ip>.sslip.io` (PocketBase pide el certificado solo, sin proxy). |
| **Amazon S3** | Un bucket privado `qhatu-demo-<cuenta>` con tres carpetas: <br>• `releases/`: versiones de la app (imágenes Docker). El EC2 las descarga al arrancar. <br>• `images/`: copia de cada foto de producto o mercado que se sube en el panel. <br>• `backups/`: respaldo de la base de datos, diario a las 03:00 (hora de Lima) o con un botón. |

No hay claves de AWS en el código ni en el EC2. La instancia usa el rol del laboratorio
(`LabInstanceProfile`) y el SDK de AWS lo toma solo.

```
 Tu PC ── deploy-aws.sh ──► S3 releases/ ──► EC2 (al arrancar descarga y levanta)
                                                │
 Navegador ── HTTPS (sslip.io) ─────────────────┤ core ──► S3 images/ y backups/
                                                └ ms-auth-trust, ms-payments-qr, ...
```

## Requisitos

- **Docker** en tu PC. No hace falta instalar la AWS CLI ni Go ni Node: si `aws` no está
  instalado, el script usa la imagen `amazon/aws-cli`.
- Una cuenta de **AWS Academy Learner Lab**.

## Paso a paso

1. En el Learner Lab pulsa **Start Lab** y espera a que el indicador se ponga verde.
2. Abre **AWS Details → AWS CLI → Show**. Copia el bloque completo a `~/.aws/credentials`:
   ```ini
   [default]
   aws_access_key_id=...
   aws_secret_access_key=...
   aws_session_token=...
   ```
   Estas credenciales vencen cuando termina la sesión del laboratorio (unas 4 h).
   En cada sesión nueva vuelve a copiarlas.
3. En la carpeta del repo, en la rama `aws-academico`:
   ```bash
   ./deploy-aws.sh up
   ```
   El script hace lo siguiente:
   - Verifica las credenciales.
   - Crea el bucket S3, la IP elástica y el grupo de seguridad (puertos 80 y 443).
   - Construye las imágenes Docker en tu PC y las sube a S3 como un release.
   - Lanza el EC2 con el rol del laboratorio.
   - Espera a que la app responda por HTTPS.

   No necesitas crear el EC2 a mano. La primera vez tarda unos 5 a 10 minutos.
4. Al final muestra la URL (`https://<ip>.sslip.io`) y la contraseña del panel `/_/`.
   Los secretos se generan una sola vez y se guardan en `deploy/aws/.env.aws` (ignorado por git).

### Comandos

| Comando | Qué hace |
|---|---|
| `./deploy-aws.sh up` | Crea o arranca todo y despliega el código actual |
| `./deploy-aws.sh update` | Sube una versión nueva del código y reinicia el EC2 para que la tome |
| `./deploy-aws.sh status` | Estado del EC2, si la app responde y cuántos objetos hay en S3 |
| `./deploy-aws.sh down` | Detiene el EC2; los datos y la IP se conservan |
| `./deploy-aws.sh destroy` | Borra todo: instancia, IP, grupo de seguridad y bucket |
| `./deploy-aws.sh logs` / `ssh` | Logs o consola del EC2. Requiere `labsuser.pem` (AWS Details → Download PEM) en `~/.ssh/labsuser.pem` |

Cuando termina la sesión, el Learner Lab detiene el EC2. Al iniciar el laboratorio otra
vez, el EC2 vuelve a arrancar solo y la app se levanta con la misma URL y los mismos datos.
Si no arranca, ejecuta `./deploy-aws.sh up`.

## Guion de la demostración (≈ 10 min)

1. **EC2 en la consola de AWS**: muestra la instancia `qhatu-demo`, su IP elástica, el rol
   `LabInstanceProfile` y el grupo de seguridad con solo 80 y 443 abiertos.
2. **La app por HTTPS**: abre `https://<ip>.sslip.io` y muestra el candado. El certificado
   lo emitió Let's Encrypt.
3. **Compra completa**:
   1. Entra con «Cliente con SMS verificado».
   2. Elige un mercado y agrega productos al carrito.
   3. Pulsa **Ir a pagar**, elige billetera digital y aprueba el pago simulado.
   4. Se muestra el comprobante con el código QR de recojo.
   5. Con «Cliente sin SMS» se ve el código de verificación (`123456`).
4. **S3 en vivo**:
   1. Sal y entra como «Administrador (panel AWS)».
   2. Abre el enlace **AWS** (`/admin/aws`). Muestra el id de la instancia, su tipo y zona, el bucket y los releases.
   3. Pulsa **Respaldar base de datos ahora** y el zip aparece en `backups/`.
5. **Imagen a S3**:
   1. En `https://<ip>.sslip.io/_/` (superusuario), edita un producto y sube una foto.
   2. Actualiza `/admin/aws`: la foto aparece en `images/products/<id>/`.
   3. Muestra el mismo objeto en la consola de S3.
6. **Despliegue continuo**: haz un cambio visible, ejecuta `./deploy-aws.sh update` y
   muestra el release nuevo en `releases/` y en el panel (campo «Versión»).

## Detalles técnicos

- Código propio de esta rama:
  - [`backend/core/awsdemo/`](../backend/core/awsdemo): cliente S3, copia de imágenes, respaldos y login de demostración.
  - [`apps/web/src/routes/admin/aws/`](../apps/web/src/routes/admin/aws): panel web.
  - [`deploy/aws/`](../deploy/aws) y [`deploy-aws.sh`](../deploy-aws.sh): despliegue.
- La demo corre con `APP_ENV=dev` a propósito. Así se cargan los usuarios de prueba, el
  código OTP visible y la compra fuera del horario de los mercados. Los datos son ficticios.
- El login de demostración (`QHATU_DEMO_LOGIN=true`) entra sin contraseña solo con 3
  usuarios de prueba. Se usa porque Google OAuth no aplica a una URL temporal.
- **HTTPS es obligatorio.** La app usa `crypto.subtle` para identificar el dispositivo, y el
  navegador solo lo permite en un contexto seguro. `sslip.io` resuelve `1-2-3-4.sslip.io` a
  `1.2.3.4`, así Let's Encrypt puede validar el dominio sin comprar uno. El certificado se
  guarda en el volumen de datos y se renueva solo.
- Si Let's Encrypt falla (por ejemplo, por límite de emisiones), `TLS=0 ./deploy-aws.sh update`
  sirve solo HTTP para depurar. El checkout no funciona sin HTTPS.
- El IMDSv2 está activado con `hop limit 2` para que el SDK dentro del contenedor alcance
  las credenciales del rol.
- `release.env` contiene los secretos y se guarda en el bucket, que es privado y bloquea
  todo acceso público. Es aceptable para una demostración académica, no para producción.
