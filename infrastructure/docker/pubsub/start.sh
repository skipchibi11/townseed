#!/bin/bash
# Pub/Sub Emulatorを起動し、トピックとサブスクリプションを作る。
# Emulatorはデータを保存しないため、起動のたびに作り直す。
set -euo pipefail

api=http://127.0.0.1:8085
project=projects/townseed-local

gcloud beta emulators pubsub start --project=townseed-local --host-port=0.0.0.0:8085 &
emulator=$!
trap 'kill "$emulator"' TERM INT
until curl -fsS "$api" >/dev/null 2>&1; do sleep 0.2; done

topic() { curl -fsS -o /dev/null -X PUT "$api/v1/$project/topics/$1"; }

# subscription <受信側>.<トピック>
subscription() {
  curl -fsS -o /dev/null -X PUT -H 'Content-Type: application/json' "$api/v1/$project/subscriptions/$1" -d "{
    \"topic\": \"$project/topics/${1#*.}\",
    \"ackDeadlineSeconds\": 30,
    \"enableMessageOrdering\": true,
    \"retryPolicy\": {\"minimumBackoff\": \"1s\", \"maximumBackoff\": \"60s\"},
    \"deadLetterPolicy\": {\"deadLetterTopic\": \"$project/topics/dead-letter\", \"maxDeliveryAttempts\": 20}
  }"
}

for name in player-events land-events inventory-events farm-events inventory-commands wallet-events wallet-commands production-events shop-events shop-commands town-events population-events building-events building-commands dead-letter; do topic "$name"; done

subscription player.land-events
subscription land.player-events
subscription land.wallet-events
subscription land.farm-events
subscription land.production-events
subscription land.shop-events
subscription land.town-events
subscription land.building-events
subscription inventory.player-events
subscription inventory.farm-events
subscription inventory.inventory-commands
subscription farm.land-events
subscription farm.inventory-events
subscription wallet.player-events
subscription wallet.wallet-commands
subscription market.wallet-events
subscription market.inventory-events
subscription production.land-events
subscription production.wallet-events
subscription production.inventory-events
subscription shop.land-events
subscription shop.wallet-events
subscription shop.inventory-events
subscription shop.shop-commands
subscription town.farm-events
subscription town.production-events
subscription town.shop-events
subscription town.population-events
subscription town.building-events
subscription population.land-events
subscription population.wallet-events
subscription population.shop-events
subscription population.building-events
subscription building.land-events
subscription building.wallet-events
subscription building.building-commands

# 失敗し続けたイベントを調査するための受け皿。最後に作り、ヘルスチェックの目印にする
curl -fsS -o /dev/null -X PUT -H 'Content-Type: application/json' \
  "$api/v1/$project/subscriptions/dead-letter.inspect" -d "{\"topic\": \"$project/topics/dead-letter\"}"
echo "topics and subscriptions are ready"
wait "$emulator"
