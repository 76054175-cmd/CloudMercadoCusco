#!/bin/bash
# Se ejecuta en el EC2 en cada arranque (qhatu.service -> qhatu-start -> boot.sh).
# Uso: boot.sh <dir-del-release> <id-del-release>
set -euo pipefail
DIR=$1
REL=$2
cd "$DIR"

if [ ! -f .loaded ]; then
	echo "Cargando imágenes del release $REL…"
	gunzip -c images.tar.gz | docker load
	touch .loaded
fi

# Datos de la instancia (IMDSv2) para el panel /admin/aws.
TOKEN=$(curl -fsS -X PUT http://169.254.169.254/latest/api/token -H 'X-aws-ec2-metadata-token-ttl-seconds: 300')
md() { curl -fsS -H "X-aws-ec2-metadata-token: $TOKEN" "http://169.254.169.254/latest/meta-data/$1"; }
cat >runtime.env <<EOF
QHATU_EC2_INSTANCE_ID=$(md instance-id)
QHATU_EC2_INSTANCE_TYPE=$(md instance-type)
QHATU_EC2_ZONE=$(md placement/availability-zone)
QHATU_RELEASE=$REL
EOF

docker compose -p qhatu --env-file release.env --env-file runtime.env -f docker-compose.aws.yml up -d --remove-orphans

# Limpieza: imágenes sin usar y releases viejos (se quedan los 2 últimos).
docker image prune -af >/dev/null || true
ls -1dt /opt/qhatu/releases/*/ 2>/dev/null | tail -n +3 | xargs -r rm -rf
echo "QhatuDigital $REL en marcha."
