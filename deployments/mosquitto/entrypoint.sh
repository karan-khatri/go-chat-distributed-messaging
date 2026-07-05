#!/bin/sh
set -e

MQTT_USERNAME="${MQTT_USERNAME:-chatapp}"
MQTT_PASSWORD="${MQTT_PASSWORD:-changeme-set-MQTT_PASSWORD-in-env}"

echo "[mosquitto] Creating password file for user: $MQTT_USERNAME"
mosquitto_passwd -b -c /mosquitto/config/passwd "$MQTT_USERNAME" "$MQTT_PASSWORD"

echo "[mosquitto] Starting broker..."
exec mosquitto -c /mosquitto/config/mosquitto.conf
