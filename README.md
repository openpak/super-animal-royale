# Super Animal Royale

OpenPak's Super Animal Royale server.

| | |
| --- | --- |
| Game | Super Animal Royale |
| Network | Nintendo Switch |
| Title ID | `0100DB3011E8C000` |
| PlayFab TitleId | `D36D` (`d36d.playfabapi.com`, recovered from Switch `v1703936` `PlayFabSharedSettings`) |
| Middleware | PlayFab Client + PlayFab Party (same-platform lobbies) + Photon PUN v2 (cross-platform party lobbies) + AWS/GCP custom HTTP + Lidgren UDP dedicated match servers |
| Licence | AGPL-3.0-only |

## What it serves

| Host | What | Served by |
| --- | --- | --- |
| `dxeotgbrpj.execute-api.us-east-1.amazonaws.com` | Two-stage matchmaker (`GET /Production/` gate check + `POST /matchmake` allocation) | this repo (`super-animal-royaled`) |
| `8p56dvts8k.execute-api.us-east-2.amazonaws.com` | Modus Switch entitlement redemption (`POST /duf16bi3p3y3ymsr`) | this repo (`super-animal-royaled`) |
| `us-central1-sar-drops.cloudfunctions.net` | EULA acceptance (`POST /acceptEula`) | this repo (`super-animal-royaled`) |
| `by697wi0bc.execute-api.us-west-2.amazonaws.com` | Launch telemetry (`POST /game-super-animal-royale/events`) | this repo (`super-animal-royaled`) |
| `d36d.playfabapi.com` | Client login, entity tokens, inventory/shop, CloudScript | [`playfab`](https://github.com/openpak/playfab) (`playfabd`, >= v0.5.0) |
| `playfab.party` | Same-platform Switch friend lobbies (`LobbyManagerPlayFabParty`, descriptor `superanimalparty`) | [`playfab`](https://github.com/openpak/playfab) (`internal/party`) |
| Photon PUN v2 (`ns.photonengine.io`) | Cross-platform party-code lobbies (`PhotonLobbyScript`) | [`photon`](https://github.com/openpak/photon) |
| Dedicated match server (UDP, future) | Authoritative 64-player Battle Royale simulation (`Lidgren.Network`, `AppIdentifier="BR2D"`) | this repo (ports `23622–23629`) |

## Run

```sh
GOWORK=off go run ./cmd/super-animal-royaled
```

| Variable | Meaning |
| --- | --- |
| `SAR_HTTP_ADDR` | HTTP listener for SAR AWS/GCP endpoints (default `:23620`) |
| `SAR_HEALTH_ADDR` | `GET /healthz` listener (default `:23621`) |
| `PLAYFAB_TITLE_ID` | PlayFab TitleId for logging/metadata (`D36D` on Switch `v1703936`) |
| `SAR_GAME_SERVER_IP` | Default dedicated Lidgren UDP game server IP returned by `/matchmake` (unset keeps matchmaking inactive) |
| `SAR_GAME_SERVER_PORT` | Default dedicated Lidgren UDP game server port returned by `/matchmake` |
| `SAR_GAME_SERVERS` | Optional per-region overrides, comma-separated `REGION=HOST:PORT` (e.g. `NA=198.51.100.10:23622,EU=198.51.100.11:23622`) |
| `SAR_MATCHMAKER_URL` | Optional explicit Stage-2 URL returned in `/Production/` `address` (defaults to `https://<Host>/matchmake` when a game server is configured) |
| `SAR_CLIENT_VERSION_KEY` | Optional comma-separated allowlist for `/Production/?client_version_key=` (e.g. `1.9.2_cvdferdwhluiu32o5`) |
| `SAR_CLIENT_VERSION` | Optional comma-separated allowlist for `/matchmake` JSON `version` (e.g. `cvdferdwhluiu32o5`) |
| `SAR_PRESENCE_COUNT` | Optional integer for `GET /api/v6/invite/animalroyale` (default `0`) |

## Docs

- [Protocol](docs/protocol.md)
- [Ports](docs/ports.md)
- [Rewards catalog generator](tools/gen_rewards.py) (reads a local Switch `data.unity3d` to emit a Rewards import JSON and optional 320x320 PNG previews)

## Licence

AGPL-3.0-only. See [LICENSE](LICENSE).
