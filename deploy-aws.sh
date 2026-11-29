#!/usr/bin/env bash
# Rama aws-academico: despliega QhatuDigital en AWS Academy (Learner Lab) con EC2 + S3.
# No forma parte del plan general del proyecto.
#
#   ./deploy-aws.sh up        crea/arranca todo y sube la versión actual del código
#   ./deploy-aws.sh update    sube una versión nueva y reinicia el EC2 para que la tome
#   ./deploy-aws.sh status    estado de la instancia, URL y contenido del bucket
#   ./deploy-aws.sh down      detiene el EC2 (los datos se conservan)
#   ./deploy-aws.sh destroy   borra instancia, IP elástica, grupo de seguridad y bucket
#   ./deploy-aws.sh ssh|logs  entra por SSH / muestra logs (requiere labsuser.pem)
#
# Requisitos en tu PC: Docker y las credenciales del laboratorio en ~/.aws/credentials
# (AWS Details > AWS CLI > Show). No hace falta instalar la AWS CLI: si no está, se usa
# la imagen amazon/aws-cli. Tampoco hace falta crear el EC2 a mano: este script lo crea.
#
# Variables opcionales: AWS_REGION (us-east-1), INSTANCE_TYPE (t3.medium), KEY_NAME (vockey),
# SSH_KEY (~/.ssh/labsuser.pem), TLS=0 (solo HTTP, para depurar; la app necesita HTTPS).
set -euo pipefail

ROOT=$(cd "$(dirname "$0")" && pwd)
DEPLOY=$ROOT/deploy/aws
WORK=$DEPLOY/.work                  # archivos temporales (ignorado por git)
SECRETS=$DEPLOY/.env.aws            # secretos generados en tu PC (ignorado por git)
NAME=qhatu-demo
REGION=${AWS_REGION:-us-east-1}
INSTANCE_TYPE=${INSTANCE_TYPE:-t3.medium}
KEY_NAME=${KEY_NAME:-vockey}
SSH_KEY=${SSH_KEY:-$HOME/.ssh/labsuser.pem}
SERVICES=(ms-auth-trust ms-payments-qr ms-logistics-dispatch ms-ratings-aggregator)

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31mError:\033[0m %s\n' "$*" >&2; exit 1; }

mkdir -p "$WORK"

# AWS CLI local o en contenedor. Las rutas de archivos son relativas a $WORK en ambos casos.
if command -v aws >/dev/null 2>&1 && [ -z "${AWS_DOCKER:-}" ]; then
	aws() { (cd "$WORK" && command aws --region "$REGION" "$@"); }
else
	command -v docker >/dev/null || die "Necesitas Docker."
	aws() {
		docker run --rm -i -v "$HOME/.aws:/root/.aws:ro" -v "$WORK:/aws" \
			-e AWS_PROFILE -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
			"${AWS_CLI_IMAGE:-amazon/aws-cli:latest}" --region "$REGION" "$@"
	}
fi

none() { [ -z "$1" ] || [ "$1" = "None" ]; }
rand() { od -An -N18 -tx1 /dev/urandom | tr -d ' \n'; }

# ---------------------------------------------------------------- recursos

identity() {
	ACCOUNT=$(aws sts get-caller-identity --query Account --output text 2>/dev/null) ||
		die "Credenciales inválidas o vencidas. En el Learner Lab: Start Lab > AWS Details > AWS CLI > Show, y pégalas en ~/.aws/credentials."
	BUCKET=${QHATU_S3_BUCKET:-$NAME-$ACCOUNT}
	log "Cuenta $ACCOUNT · región $REGION · bucket $BUCKET"
}

ensure_bucket() {
	if aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1; then return; fi
	log "Creando bucket S3 $BUCKET"
	if [ "$REGION" = us-east-1 ]; then
		aws s3api create-bucket --bucket "$BUCKET" >/dev/null
	else
		aws s3api create-bucket --bucket "$BUCKET" --create-bucket-configuration "LocationConstraint=$REGION" >/dev/null
	fi
	aws s3api put-public-access-block --bucket "$BUCKET" --public-access-block-configuration \
		BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
}

ensure_secrets() {
	[ -f "$SECRETS" ] && return
	log "Generando secretos en deploy/aws/.env.aws (no se sube a git)"
	umask 077
	cat >"$SECRETS" <<EOF
# Secretos de la demo en AWS (generados por deploy-aws.sh). No subir a git.
PB_SUPERUSER_EMAIL=super@qhatu.test
PB_SUPERUSER_PASSWORD=$(rand)
SEED_DEV_PASSWORD=$(rand)
INTERNAL_SECRET=$(rand)
QR_SIGNING_SECRET=$(rand)
OTP_FIXED_CODE=123456
EOF
}

find_address() {
	read -r ALLOC IP < <(aws ec2 describe-addresses --filters "Name=tag:Name,Values=$NAME" \
		--query 'Addresses[0].[AllocationId,PublicIp]' --output text)
	none "${ALLOC:-}" && ALLOC='' IP=''
	DOMAIN=${IP:+${IP//./-}.sslip.io}
}

ensure_address() {
	find_address
	if [ -z "$ALLOC" ]; then
		log "Reservando IP elástica"
		read -r ALLOC IP < <(aws ec2 allocate-address --domain vpc \
			--tag-specifications "ResourceType=elastic-ip,Tags=[{Key=Name,Value=$NAME}]" \
			--query '[AllocationId,PublicIp]' --output text)
		DOMAIN=${IP//./-}.sslip.io
	fi
	log "IP $IP · dominio $DOMAIN"
}

ensure_sg() {
	VPC=$(aws ec2 describe-vpcs --filters Name=isDefault,Values=true --query 'Vpcs[0].VpcId' --output text)
	none "$VPC" && die "La cuenta no tiene VPC por defecto."
	SG=$(aws ec2 describe-security-groups --filters "Name=group-name,Values=$NAME" "Name=vpc-id,Values=$VPC" \
		--query 'SecurityGroups[0].GroupId' --output text)
	if none "$SG"; then
		log "Creando grupo de seguridad (80 y 443 abiertos)"
		SG=$(aws ec2 create-security-group --group-name "$NAME" --vpc-id "$VPC" \
			--description "QhatuDigital demo: HTTP/HTTPS" --query GroupId --output text)
		for p in 80 443; do
			aws ec2 authorize-security-group-ingress --group-id "$SG" --protocol tcp --port "$p" --cidr 0.0.0.0/0 >/dev/null
		done
	fi
}

find_instance() {
	read -r INSTANCE STATE < <(aws ec2 describe-instances --filters "Name=tag:Name,Values=$NAME" \
		"Name=instance-state-name,Values=pending,running,stopping,stopped" \
		--query 'Reservations[0].Instances[0].[InstanceId,State.Name]' --output text)
	none "${INSTANCE:-}" && INSTANCE='' STATE=''
	return 0
}

ami() {
	local id
	id=$(aws ssm get-parameters --names /aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64 \
		--query 'Parameters[0].Value' --output text 2>/dev/null) || true
	if none "$id"; then
		id=$(aws ec2 describe-images --owners amazon --filters 'Name=name,Values=al2023-ami-2023*-x86_64' \
			'Name=state,Values=available' --query 'sort_by(Images,&CreationDate)[-1].ImageId' --output text)
	fi
	none "$id" && die "No se encontró la AMI de Amazon Linux 2023."
	echo "$id"
}

ensure_instance() {
	find_instance
	case "$STATE" in
	"")
		local image key=()
		image=$(ami)
		aws ec2 describe-key-pairs --key-names "$KEY_NAME" >/dev/null 2>&1 && key=(--key-name "$KEY_NAME")
		sed -e "s/__BUCKET__/$BUCKET/" -e "s/__REGION__/$REGION/" "$DEPLOY/user-data.sh" >"$WORK/user-data.rendered.sh"
		log "Lanzando EC2 $INSTANCE_TYPE (Amazon Linux 2023, rol LabInstanceProfile)"
		INSTANCE=$(aws ec2 run-instances --image-id "$image" --instance-type "$INSTANCE_TYPE" "${key[@]}" \
			--security-group-ids "$SG" --iam-instance-profile Name=LabInstanceProfile \
			--metadata-options HttpEndpoint=enabled,HttpTokens=required,HttpPutResponseHopLimit=2 \
			--block-device-mappings 'DeviceName=/dev/xvda,Ebs={VolumeSize=20,VolumeType=gp3}' \
			--user-data file://user-data.rendered.sh \
			--tag-specifications "ResourceType=instance,Tags=[{Key=Name,Value=$NAME}]" \
			--query 'Instances[0].InstanceId' --output text)
		;;
	stopping | stopped)
		log "Arrancando EC2 $INSTANCE"
		aws ec2 wait instance-stopped --instance-ids "$INSTANCE"
		aws ec2 start-instances --instance-ids "$INSTANCE" >/dev/null
		;;
	pending | running)
		log "Reiniciando EC2 $INSTANCE para que tome la versión nueva"
		aws ec2 wait instance-running --instance-ids "$INSTANCE"
		aws ec2 reboot-instances --instance-ids "$INSTANCE"
		;;
	esac
	aws ec2 wait instance-running --instance-ids "$INSTANCE"
	aws ec2 associate-address --instance-id "$INSTANCE" --allocation-id "$ALLOC" --allow-reassociation >/dev/null
	log "EC2 $INSTANCE en ejecución con IP $IP"
}

# ---------------------------------------------------------------- release

release() {
	local rel dir images=()
	rel=$(date -u +%Y%m%d-%H%M%S)-$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo local)
	dir=$WORK/release
	rm -rf "$dir" && mkdir -p "$dir"

	log "Construyendo imágenes ($rel)"
	docker build --platform linux/amd64 -t "qhatu/core:$rel" "$ROOT"
	images+=("qhatu/core:$rel")
	for s in "${SERVICES[@]}"; do
		docker build --platform linux/amd64 -q -f "$ROOT/backend/Dockerfile.service" --build-arg "SERVICE=$s" \
			-t "qhatu/$s:$rel" "$ROOT/backend" >/dev/null
		images+=("qhatu/$s:$rel")
	done
	docker save "${images[@]}" | gzip -1 >"$dir/images.tar.gz"

	local serve="--http=0.0.0.0:8080 --dir=/app/pb_data"
	[ "${TLS:-1}" != 0 ] && serve="--http=0.0.0.0:8080 --https=0.0.0.0:8443 --dir=/app/pb_data $DOMAIN"
	local url=https://$DOMAIN
	[ "${TLS:-1}" = 0 ] && url=http://$DOMAIN
	{
		grep -v '^#' "$SECRETS"
		cat <<EOF
TZ=America/Lima
AWS_REGION=$REGION
QHATU_S3_BUCKET=$BUCKET
QHATU_IMAGE_TAG=$rel
QHATU_SERVE_ARGS=$serve
QHATU_PUBLIC_URL=$url
CORE_INTERNAL_URL=http://core:8091
EOF
	} >"$dir/release.env"
	chmod 600 "$dir/release.env"
	cp "$DEPLOY/docker-compose.aws.yml" "$DEPLOY/boot.sh" "$dir/"
	echo "$rel" >"$WORK/current.txt"

	log "Subiendo a s3://$BUCKET/releases/$rel/ ($(du -h "$dir/images.tar.gz" | cut -f1))"
	aws s3 cp --recursive --only-show-errors release/ "s3://$BUCKET/releases/$rel/"
	aws s3 cp --only-show-errors current.txt "s3://$BUCKET/releases/current.txt"
	# Se quedan los 3 releases más recientes.
	aws s3 ls "s3://$BUCKET/releases/" | awk '/PRE/{print $2}' | sort | head -n -3 | while read -r old; do
		aws s3 rm --recursive --only-show-errors "s3://$BUCKET/releases/$old" </dev/null
	done
	docker rmi "${images[@]}" >/dev/null 2>&1 || true
	rm -rf "$dir"
}

wait_healthy() {
	local url=https://$DOMAIN
	[ "${TLS:-1}" = 0 ] && url=http://$DOMAIN
	log "Esperando a la app en $url (el primer arranque instala Docker y tarda ~5 min)"
	for _ in $(seq 1 90); do
		if curl -fsS --max-time 10 "$url/api/qhatu/health" >/dev/null 2>&1; then
			echo
			summary
			return
		fi
		printf '.'
		sleep 10
	done
	echo
	die "La app no respondió a tiempo. Revisa con: ./deploy-aws.sh logs"
}

summary() {
	local url=https://$DOMAIN
	[ "${TLS:-1}" = 0 ] && url=http://$DOMAIN
	cat <<EOF

  QhatuDigital en AWS
  ─────────────────────────────────────────────
  App              $url
  Panel AWS        $url/admin/aws   (entrar como «Administrador»)
  Panel PocketBase $url/_/
                   $(grep '^PB_SUPERUSER_EMAIL=' "$SECRETS" | cut -d= -f2) / $(grep '^PB_SUPERUSER_PASSWORD=' "$SECRETS" | cut -d= -f2)
  EC2              $INSTANCE ($INSTANCE_TYPE, $REGION)
  S3               s3://$BUCKET

EOF
}

# ---------------------------------------------------------------- comandos

ssh_open() {
	[ -f "$SSH_KEY" ] || die "Descarga labsuser.pem (AWS Details > Download PEM) y guárdalo en $SSH_KEY (o define SSH_KEY)."
	chmod 600 "$SSH_KEY"
	ensure_sg
	local me
	me=$(curl -fsS https://checkip.amazonaws.com | tr -d '[:space:]')
	aws ec2 authorize-security-group-ingress --group-id "$SG" --protocol tcp --port 22 --cidr "$me/32" >/dev/null 2>&1 || true
	find_address
	[ -n "$IP" ] || die "No hay IP elástica; ejecuta primero ./deploy-aws.sh up"
}

cmd=${1:-help}
case "$cmd" in
up)
	identity
	ensure_bucket
	ensure_secrets
	ensure_address
	ensure_sg
	release
	ensure_instance
	wait_healthy
	;;
update)
	identity
	ensure_secrets
	find_address
	find_instance
	[ -n "$INSTANCE" ] && [ -n "$IP" ] || die "No hay nada desplegado; usa ./deploy-aws.sh up"
	ensure_sg
	release
	ensure_instance
	wait_healthy
	;;
status)
	identity
	find_address
	find_instance
	echo "  EC2: ${INSTANCE:-(no existe)} ${STATE:+[$STATE]}"
	echo "  IP:  ${IP:-(sin IP elástica)}"
	if [ -n "$DOMAIN" ]; then
		if curl -fsS --max-time 10 "https://$DOMAIN/api/qhatu/health" >/dev/null 2>&1; then
			echo "  App: https://$DOMAIN  (responde)"
		else
			echo "  App: https://$DOMAIN  (no responde)"
		fi
	fi
	echo "  S3:  s3://$BUCKET"
	for p in images backups releases; do
		n=$(aws s3 ls --recursive "s3://$BUCKET/$p/" 2>/dev/null | wc -l || true)
		echo "       $p/: $n objetos"
	done
	;;
down)
	identity
	find_instance
	[ -n "$INSTANCE" ] || die "No hay instancia."
	log "Deteniendo $INSTANCE (los datos y la IP se conservan; ./deploy-aws.sh up la vuelve a arrancar)"
	aws ec2 stop-instances --instance-ids "$INSTANCE" >/dev/null
	aws ec2 wait instance-stopped --instance-ids "$INSTANCE"
	;;
destroy)
	identity
	read -r -p "Esto borra la instancia, la IP, el grupo de seguridad y el bucket $BUCKET con todo su contenido. Escribe $NAME para confirmar: " ok
	[ "$ok" = "$NAME" ] || die "Cancelado."
	find_instance
	if [ -n "$INSTANCE" ]; then
		log "Terminando $INSTANCE"
		aws ec2 terminate-instances --instance-ids "$INSTANCE" >/dev/null
		aws ec2 wait instance-terminated --instance-ids "$INSTANCE"
	fi
	find_address
	[ -n "$ALLOC" ] && { log "Liberando IP $IP"; aws ec2 release-address --allocation-id "$ALLOC"; }
	VPC=$(aws ec2 describe-vpcs --filters Name=isDefault,Values=true --query 'Vpcs[0].VpcId' --output text)
	SG=$(aws ec2 describe-security-groups --filters "Name=group-name,Values=$NAME" "Name=vpc-id,Values=$VPC" \
		--query 'SecurityGroups[0].GroupId' --output text)
	none "$SG" || { log "Borrando grupo de seguridad"; aws ec2 delete-security-group --group-id "$SG"; }
	if aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1; then
		log "Borrando bucket $BUCKET"
		aws s3 rb --force "s3://$BUCKET" >/dev/null
	fi
	log "Listo. Los secretos locales siguen en deploy/aws/.env.aws."
	;;
ssh)
	identity
	ssh_open
	exec ssh -i "$SSH_KEY" -o StrictHostKeyChecking=accept-new "ec2-user@$IP"
	;;
logs)
	identity
	ssh_open
	exec ssh -i "$SSH_KEY" -o StrictHostKeyChecking=accept-new "ec2-user@$IP" \
		'sudo journalctl -u qhatu --no-pager -n 30; echo; sudo docker ps; echo; sudo docker logs --tail 80 qhatu-core-1'
	;;
*)
	sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//'
	;;
esac
