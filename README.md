# Super Animal Royale

OpenPak's Super Animal Royale server.

| | |
| --- | --- |
| Game | Super Animal Royale |
| Network | Nintendo Switch |
| Title ID | `0100DB3011E8C000` |
| PlayFab TitleId | `D36D` (`d36d.playfabapi.com`, recovered from Switch `v1703936` `PlayFabSharedSettings`) |
| Middleware | PlayFab Client + Multiplayer Servers + Matchmaking/QoS + Party (no Photon realtime, no NEX) |
| Licence | AGPL-3.0-only |

Voice/chat relay defers to the shared [`playfab`](https://github.com/openpak/playfab) service.

## What it serves

| Host | What | Served by |
| --- | --- | --- |
| `d36d.playfabapi.com` | Client login, entity tokens, optional Rewards shop | [`playfab`](https://github.com/openpak/playfab) (`playfabd`, >= v0.5.0) |
| `d36d.playfabapi.com` (future) | Multiplayer servers, matchmaking, QoS | this repo (`super-animal-royaled`) |
| `playfab.party` | Voice/chat/networks (Party native) | [`playfab`](https://github.com/openpak/playfab) (`internal/party`) |

## Run

```sh
go run ./cmd/super-animal-royaled
```

| Variable | Meaning |
| --- | --- |
| `SAR_HTTP_ADDR` | PlayFab tenant listener (default `:23620`) |
| `SAR_HEALTH_ADDR` | `GET /healthz` (default `:23621`) |
| `PLAYFAB_TITLE_ID` | PlayFab TitleId for this title (`D36D` on Switch `v1703936`; unset leaves tenant stub routes answering 501) |

## Docs

- [Protocol](docs/protocol.md)
- [Ports](docs/ports.md)
- [Rewards catalog generator](tools/gen_rewards.py) (reads a local Switch `data.unity3d` to emit a Rewards import JSON and optional 320x320 PNG previews)

## Licence

AGPL-3.0-only. See [LICENSE](LICENSE).
