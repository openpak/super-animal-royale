# Ports

| Port | Use |
| --- | --- |
| 23620 | Plain HTTP for SAR-specific AWS/GCP endpoints (two-stage matchmaker `/Production/` + `/matchmake`, Modus entitlement redemption `/duf16bi3p3y3ymsr`, EULA `/acceptEula`, telemetry `/game-super-animal-royale/events`, Discord widget `/api/v6/invite/animalroyale`) behind TLS termination |
| 23621 | `/healthz` |
| 23622–23629 | Reserved for dedicated Lidgren UDP game server instances (`AppIdentifier="BR2D"`), once implemented |

23620–23629 is this title's pre-assigned block; do not change it.
