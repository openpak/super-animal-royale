# Super Animal Royale (Switch) — wire facts

Title ID `0100DB3011E8C000`, Unity 2019.4.27f1 (IL2CPP v24), Switch update
`v1703936` (`0x001a0000`, client `1.9.2`, key `1.9.2_cvdferdwhluiu32o5`).
Every fact below comes from static binary and IL2CPP metadata analysis of
`v1703936`; keep this file in step with `cmd/super-animal-royaled`.

## Architecture summary

Super Animal Royale on Switch uses **four distinct network layers**:

1. **PlayFab Client (`d36d.playfabapi.com`)**: Nintendo Service Account login,
   optional Super Animal Account (email/password) login/linking, player
   profile/stats/user data/title data, inventory/catalog/stores, and 14 legacy
   CloudScript RPCs (`/Client/ExecuteCloudScript`). Served by the shared
   `playfab` service (`playfabd`). PlayFab Multiplayer Servers and PlayFab
   Matchmaking APIs (`PlayFabMultiplayerAPI`) are present in the SDK assembly
   but have **zero callers** in game code.
2. **Custom SAR HTTP endpoints (AWS API Gateway + GCP Cloud Functions)**:
   two-stage matchmaking (`dxeotgbrpj.execute-api.us-east-1.amazonaws.com` ->
   stage-2 `POST`), Switch eShop entitlement redemption
   (`8p56dvts8k.execute-api.us-east-2.amazonaws.com`), EULA acceptance
   (`us-central1-sar-drops.cloudfunctions.net`), and launch telemetry
   (`by697wi0bc.execute-api.us-west-2.amazonaws.com`). Served by
   `super-animal-royaled` on port `23620`.
3. **Pre-match party lobbies (dual stack)**:
   - **Same-platform Switch friend lobbies**: `MainMenuLobbyScript` calls
     `Modus.LobbyManager.Default`, which initializes
     `Modus.LobbyManagerPlayFabParty` (`PlayFabPartySingleton`, network
     descriptor `superanimalparty`) backed by statically-linked
     `PlayFabParty.dll` native (`playfab.party` + `d36d.playfabapi.com`
     `/Party/RequestParty` and `/MultiplayerServer/ListPartyQosServers`).
   - **Cross-platform party-code lobbies**: `PhotonLobbyScript` uses Photon
     PUN v2 (`Photon3Unity3D.dll`, `PhotonRealtime.dll`,
     `PhotonUnityNetworking.dll`, `CreatePartyPhoton` / `JoinPartyPhoton`,
     `ns.photonengine.io`). Both lobby layers only synchronize party state and
     broadcast the matchmaker's `{serverIP, serverPort}` to party members.
4. **Dedicated game server (authoritative Lidgren UDP)**: **Lidgren is live**
   on Switch `v1703936` (not dead PC legacy as assumed during initial v0
   string-only recon). After matchmaking returns `{serverIP, serverPort}`,
   every player opens a `Lidgren.Network.NetClient` UDP connection directly to
   the authoritative 64-player match server.

## Custom HTTP endpoints (`super-animal-royaled`)

### 1. Stage-1 matchmaker gate check

- Host: `dxeotgbrpj.execute-api.us-east-1.amazonaws.com`
- Request: `GET /Production/?client_version_key=1.9.2_cvdferdwhluiu32o5&region=<region>` (15s timeout)
- Response (`200 OK`, `application/json`):
  - Active: `{"address": "<stage-2-matchmaker-url>"}`
  - Inactive / error: `{"message": "Servers are not active"}` (or another reason
    string; client matches substrings `"beavers are updating the game"`,
    `"game client is out of date"`, and `"Couldn't find custom match id"` to
    choose localized dialogs).

### 2. Stage-2 matchmaker allocation

- URL: exact `address` returned by Stage 1 (`POST /matchmake` when served by
  `super-animal-royaled`, 22s timeout)
- Headers: `Content-Type: application/json`
- Request JSON:

```json
{
  "ticket": "<playfab-session-ticket-or-token>",
  "game_mode": "solo",
  "region": "NA",
  "platform": 3,
  "version": "cvdferdwhluiu32o5",
  "server_id": "<optional-private-match-code>",
  "private": false,
  "players": ["<playfab-id>"]
}
```

- Response (`200 OK`, `application/json`):
  - Match found: `{"success": true, "serverIP": "<host-or-ip>", "serverPort": 23622}`
  - Failure: `{"success": false, "failCode": 503, "failMsg": "beavers are updating the game"}`

### 3. Modus Switch entitlement redemption

- Host: `8p56dvts8k.execute-api.us-east-2.amazonaws.com`
- Caller: `Modus.EntitlementManager` (`RedeemEndpoint`)
- Request: `POST /duf16bi3p3y3ymsr?client=1.9.2_cvdferdwhluiu32o5` (22s timeout)
- Headers: `Content-Type: application/json`
- Request JSON:

```json
{
  "clientClaims": ["<dlc-token>"],
  "entityToken": "<playfab-entity-token>",
  "platformToken": "<nintendo-platform-token>"
}
```

- Response (`200 OK`, `application/json`, `Modus.EntitlementManager.RedeemResponse`):

```json
{
  "granted": [],
  "revoked": [],
  "platformError": ""
}
```

- Client behaviour: non-200 responses schedule retries; unparseable JSON is
  treated as fatal; a non-empty numeric `platformError` is displayed via
  `nn::err::Show` (module `0x0a3e`); entries in `granted` prefixed with `"VC"`
  parse the numeric suffix as virtual currency grants.

### 4. EULA acceptance

- Host: `us-central1-sar-drops.cloudfunctions.net`
- Caller: `Modus.Eula.Eula_Window`
- Request: `POST /acceptEula` (`Content-Type: application/json`)
- Request JSON: `{"playfab": "<playfab-id>", "email": "<email-or-playfab-id>"}`
- Response: `200 OK` JSON (`{"status": "ok"}`; client logs response text only).

### 5. Launch telemetry

- Host: `by697wi0bc.execute-api.us-west-2.amazonaws.com`
- Request: `POST /game-super-animal-royale/events`
- Headers: `Content-Type: application/json`, `X-Api-Version: 1.1.0`,
  `Authorization: <client-key>` (ignored by OpenPak; never stored or logged)
- Request JSON:

```json
{
  "user_id": "<playfab-id>",
  "type": "game_launch",
  "identifiers": {
    "resolution": "1280x720",
    "language": "English",
    "os": "..."
  }
}
```

- Response: `200 OK` JSON (`{"status": "ok"}`; client checks `isNetworkError` only).

### 6. Non-game HTTP hosts

- `discordapp.com`: `GET /api/v6/invite/animalroyale?with_counts=true` ->
  `{"approximate_presence_count": <int>}` (optional menu player count badge;
  answered on `super-animal-royaled` if redirected).
- `animalroyale.com/assets/...`: menu news banner textures and privacy policy.

## Dedicated game server (Lidgren UDP)

`Assembly-CSharp` connects to `{serverIP}:{serverPort}` over UDP using
`Lidgren.Network.NetClient`:

- **AppIdentifier**: `"BR2D"`
- **Connection Hail payload**: `NetBuffer.Write("cvdferdwhluiu32o5")`
- **Peer configuration**: `MaximumHandshakeAttempts = 1`,
  `UseMessageRecycling = true`, `RecycledCacheMaxCount = 256`,
  `EnableMessageType(ConnectionLatencyUpdated)`
- **Handshake packet sequence** (`NetDeliveryMethod.ReliableOrdered`, channel `0`):
  1. **S->C Packet `0x00`**: `AllowJoin` (`me (client) received did allow join`).
  2. **C->S Packet `0x01`**: `PlayFabAuth` (`me (client) sending playfab auth`) —
     PlayFab ID, SessionTicket, device ID / `"console"` / device model / GPU /
     system memory (`int32`) / CPU / OS / username, debug flag (`bool`), display
     name, crossplay flag (`bool`), platform (`byte`), optional string, party
     and loadout metadata.
  3. **S->C Packet `0x02`**: `PlayFabAuthSuccess` — `bool success`; on success,
     `byte status` (`1` = OK; other values read `string reason` + `int64` expiry).
  4. **C->S Packet `0x03`**: `ClientReady` (`me (client) sending ready to server`)
     — 11 `uint16` cosmetic IDs, `byte` weapon-skin count + `(uint16, byte)`
     pairs, trailing `bool`.
  5. **S->C Packet `0x0b` (11)**: `WaitingForLobbyFriends` (when waiting on
     party members).
  6. **S->C Packet `0x0e` (14)**: `ServerConfirmedReady` (assigns player ID;
     client replies with ready-confirmation packet), followed by the
     authoritative 64-player Battle Royale simulation loop.

## PlayFab (`d36d.playfabapi.com`) surface and `playfabd` gaps

TitleId `D36D` (`UnitySDK-2.84.200402`) is already registered in the shared
`platforms/switch/games/playfab` (`playfabd`) service with opt-in Rewards shop
support (`PLAYFAB_REWARDS_TITLES=D36D=super-animal-royale:ST`).

### Client API calls made by `v1703936`

| PlayFab operation | Status in shared `playfabd` |
| --- | --- |
| `/Client/LoginWithNintendoServiceAccount` | Supported |
| `/Client/LinkNintendoServiceAccount`, `/Client/UnlinkNintendoServiceAccount` | Supported |
| `/Client/GetTitleData`, `/Client/GetUserData`, `/Client/UpdateUserData`, `/Client/GetUserReadOnlyData` | Supported |
| `/Client/GetUserInventory`, `/Client/GetCatalogItems`, `/Client/GetStoreItems`, `/Client/PurchaseItem` | Supported (via Rewards adapter) |
| `/Client/WritePlayerEvent` | Supported |
| `/MultiplayerServer/ListPartyQosServers`, `/Party/RequestParty`, `/Authentication/GetEntityToken` | Supported (used by native `PlayFabParty.dll`) |
| `/Client/GetPlayerCombinedInfo` | **Missing in `playfabd`** (4 call sites; used on menu load) |
| `/Client/GetPlayerStatistics` | **Missing in `playfabd`** (3 call sites) |
| `/Client/GetAccountInfo` | **Missing in `playfabd`** (3 call sites) |
| `/Client/GetTime` | **Missing in `playfabd`** (2 call sites; helper also implemented in `super-animal-royaled`) |
| `/Client/ConsumeItem` | **Missing in `playfabd`** (2 call sites) |
| `/Client/PayForPurchase` | **Missing in `playfabd`** (2 call sites) |
| `/Client/WriteTitleEvent` | **Missing in `playfabd`** (12 call sites; helper also implemented in `super-animal-royaled`) |
| `/Client/RegisterPlayFabUser`, `/Client/LoginWithEmailAddress`, `/Client/LoginWithPlayFab`, `/Client/AddUsernamePassword`, `/Client/SendAccountRecoveryEmail` | **Missing in `playfabd`** (optional Super Animal Account email login/linking) |
| `/Client/ExecuteCloudScript` (SAR functions below) | **Missing in `playfabd`** (currently only handles Grounded functions) |

### SAR `ExecuteCloudScript` functions

All 14 custom server scripts invoked via `/Client/ExecuteCloudScript`:

| `FunctionName` | Observed `FunctionParameter` keys | Purpose |
| --- | --- | --- |
| `getItemStore` | `{"storeKey": "StoreCoinsInfo1.9.2" \| "StoreTicketsInfo1.9.2"}` | Rotating shop listings |
| `purchaseFromItemStore4` | `{"storeKey", "buyItem", "type", "entityToken"}` | Shop item purchase (`PetStore2`, coins/tickets stores) |
| `attemptClaimMilestoneReward` | `{"listKey": "Milestones_1.9.1", "key"}` | Claim single milestone |
| `attemptClaimAllMilestoneRewards` | `{"listKey": "Milestones_1.9.1"}` | Claim all completed milestones |
| `attemptPurchaseAnimalPassOrArchiveS10` | `{"passID", "entityToken"}` | Purchase current/archive Animal Pass (`BP_S10.0`) |
| `attemptPurchaseAnimalPassTierWithClaim` | `{"passID", "tier", "entityToken"}` | Purchase & claim pass tier |
| `attemptActivateAnimalPassArchive` | `{"passID", "entityToken"}` | Activate archived Animal Pass |
| `claimAllTiersAnimalPass` | `{"passID", "entityToken"}` | Claim all unlocked Animal Pass tiers |
| `attemptRefreshDailiesAndWeeklies6` | `{"entityToken"}` | Refresh daily/weekly challenges |
| `attemptUnlockAnimal` | `{"animalId"}` | Unlock animal breed from DNA |
| `attemptUseMagnet` | `{"dna"}` | Activate DNA magnet |
| `attemptRedeemCouponCode` | `{"theCode"}` | Redeem promo coupon code |
| `reportPlayerPostMatch` | `{"targetId", "targetName", "reason", "matchId", "myName"}` | Post-match player report |
| `onConsoleUnlink` | — | Post-unlink cleanup |

## Explicitly absent

- NEX/PRUDP/`srv.nintendo.net`, EOS, Demonware, Steamworks, RakNet, gRPC,
  Mirror, MLAPI, and `PlayFabMultiplayerAPI` calls from game code (`0` callers).
- UNet HLAPI (`NetworkIdentity`/`SyncVar`/`ClientRpc`) — only always-linked
  Unity engine stubs remain.

## Remaining blockers

1. **Latest Switch update (`v2949120` / `0x002d0000`)**: local recon targets
   `v1703936` (`0x001a0000`, Jan 2024); version keys and packet formats should
   be re-checked against `v2949120` before live production rollout.
2. **Shared `playfabd` additions**: add `/Client/GetPlayerCombinedInfo`,
   `/Client/GetPlayerStatistics`, `/Client/GetTime`, `/Client/GetAccountInfo`,
   `/Client/ConsumeItem`, `/Client/WriteTitleEvent`, and SAR's CloudScript
   handlers for `D36D`.
3. **DNS/SSL redirect profile (`nx-baas` / `switch-patcher`)**: forward the
   four AWS/GCP hosts (`dxeotgbrpj.execute-api.us-east-1.amazonaws.com`,
   `8p56dvts8k.execute-api.us-east-2.amazonaws.com`,
   `us-central1-sar-drops.cloudfunctions.net`,
   `by697wi0bc.execute-api.us-west-2.amazonaws.com`) to `super-animal-royaled`
   and Photon PUN v2 hosts to OpenPak's Photon service.
4. **Authoritative Lidgren UDP game server**: full 64-player Battle Royale
   simulation + Lidgren `BR2D` packet protocol (handshake packets `0x00`–`0x0e`
   and in-match simulation packets) on ports `23622–23629`.
