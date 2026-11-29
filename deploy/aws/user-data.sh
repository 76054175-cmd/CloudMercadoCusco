#!/bin/bash
# User data del EC2 (Amazon Linux 2023). Se ejecuta solo en el primer arranque.
# deploy-aws.sh reemplaza __BUCKET__ y __REGION__ antes de lanzar la instancia.
set -euxo pipefail

dnf install -y docker
systemctl enable --now docker
mkdir -p /usr/local/lib/docker/cli-plugins
curl -fsSL https://github.com/docker/compose/releases/latest/download/docker-compose-linux-x86_64 \
	-o /usr/local/lib/docker/cli-plugins/docker-compose
chmod +x /usr/local/lib/docker/cli-plugins/docker-compose

mkdir -p /etc/qhatu /opt/qhatu/releases
cat >/etc/qhatu/bucket.env <<'EOF'
QHATU_S3_BUCKET=__BUCKET__
AWS_REGION=__REGION__
EOF

# En cada arranque: lee releases/current.txt de S3, descarga ese release y ejecuta su boot.sh.
# Las credenciales salen del rol LabInstanceProfile (no hay claves en la instancia).
cat >/usr/local/bin/qhatu-start <<'EOF'
#!/bin/bash
set -euo pipefail
set -a; . /etc/qhatu/bucket.env; set +a
for i in $(seq 1 30); do
	REL=$(aws s3 cp "s3://$QHATU_S3_BUCKET/releases/current.txt" - 2>/dev/null | tr -d '[:space:]') && [ -n "$REL" ] && break
	echo "Esperando releases/current.txt en S3…"; sleep 10
done
DIR=/opt/qhatu/releases/$REL
if [ ! -f "$DIR/.ok" ]; then
	mkdir -p "$DIR"
	aws s3 cp --recursive --only-show-errors "s3://$QHATU_S3_BUCKET/releases/$REL/" "$DIR/"
	touch "$DIR/.ok"
fi
exec bash "$DIR/boot.sh" "$DIR" "$REL"
EOF
chmod +x /usr/local/bin/qhatu-start

cat >/etc/systemd/system/qhatu.service <<'EOF'
[Unit]
Description=QhatuDigital (release desde S3)
After=docker.service network-online.target
Wants=network-online.target
Requires=docker.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/bin/qhatu-start
TimeoutStartSec=900

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now qhatu.service
