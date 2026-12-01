# Bunny Burrow Game

## Objective 1 – Deployment

**Live deployment:** https://bunnyburrowgame.fun

The app runs with Docker Compose, locally on port 8080 and on our DigitalOcean server with HTTPS.

| Container | What it does |
| --- | --- |
| `nginx` | Reverse proxy and the only public entry point; forwards pages (`/`) and WebSockets (`/ws`) to the app |
| `app` | Go `net/http` server; serves the game and runs the real-time game server (frontend is built with Node inside the Docker build) |
| `db` | PostgreSQL 16, in its own container with a named volume |

### Running locally
```bash
docker compose up --build
```
Then open http://localhost:8080. Only Docker is needed; the first build takes a few minutes. Stop with `docker compose down`.

### Deployment (server only)
- The domain `bunnyburrowgame.fun` points to the DigitalOcean droplet with a DNS A record.
- The server uses `compose.prod.yml` and `nginx/nginx.prod.conf`: nginx listens on ports 80 and 443, and HTTP requests redirect (301) to the same path on HTTPS.
- The certificate comes from Let's Encrypt via Certbot (`certbot certonly --standalone -d bunnyburrowgame.fun`) and stays in `/etc/letsencrypt` on the server.
- The database password is in a `.env` file on the server (`POSTGRES_PASSWORD`).
- Start or update after new commits:
  ```bash
  git pull
  docker compose -f compose.prod.yml up -d --build
  ```
- Containers restart automatically (`restart: unless-stopped`) after a crash or reboot.

### Security
- The database has no published port, so it is not reachable from the internet.
- The certificate private key and `.env` are never committed (`.gitignore` covers `.env` and `*.pem`).
- The server firewall only allows ports 22, 80, and 443.
- Every response includes `X-Content-Type-Options: nosniff`.
---
## Objective 2 - User Authentication & Account Management

### Overview

Bunny Burrow includes a user authentication system that lets players
create accounts and return to the game with the same identity. Instead
of relying only on a temporary guest name, players can register with a
username and password, choose a bunny fur color, and log in again during
later sessions.

Authentication is handled by a separate Go service in the `auth/`
directory. Keeping account management separate from the main game server
makes the system easier to maintain: the auth service manages
registration and login, while the main application focuses on the game
and real-time multiplayer connections.

### How Authentication Works

When a player registers, the auth server validates the submitted account
information and stores the new account in PostgreSQL. Passwords are
hashed with `bcrypt` before they are saved, so the database does not
store users' plaintext passwords. User records also contain
account-related information, including the player's selected fur color
and game statistics.

When a player logs in, the auth server checks the submitted credentials
against the stored account. If they are valid, it creates a JSON Web
Token (JWT) and signs it using the RSA private key. The token includes
claims such as the user's identity, issuer, audience, and expiration
time. It is returned to the browser in an `HttpOnly` cookie named
`auth_token`, which helps prevent client-side JavaScript from reading
the token.

The main application can verify JWT signatures using the corresponding
RSA public key. This allows it to check that a token was issued by the
trusted auth service without needing access to the private signing key.

### RSA Key Management

The auth server manages its RSA keys automatically. When it starts, it
checks whether a private key already exists. If one is not present, it
generates a new 2048-bit RSA keypair. The private key is used only by
the auth service to sign tokens, while the public key is shared with the
main application for verification.

Docker named volumes keep the keys available across container restarts
and rebuilds. The auth container mounts the volume containing the
private key, and the app receives the shared public key through a
read-only mount. This separation prevents the game server from accessing
the private signing key. Key files are excluded from Git, so they are
not committed to the repository.

### Authentication Endpoints

The auth server exposes the following HTTP endpoints:

  -----------------------------------------------------------------------
  Method                  Endpoint                Purpose
  ----------------------- ----------------------- -----------------------
  `POST`                  `/register`             Validates information
                                                  and creates a user
                                                  account

  `POST`                  `/login`                Checks credentials and
                                                  issues an
                                                  authentication cookie

  `POST`                  `/logout`               Clears the
                                                  authentication cookie

  `GET`                   `/health`               Reports whether the
                                                  auth server is healthy
  -----------------------------------------------------------------------

### Docker Integration and Testing

The auth server runs as its own service alongside the game application
and PostgreSQL database through Docker Compose. A health check allows
dependent services to wait for the auth server to become ready. In
production, the application is served through Nginx over HTTPS, and the
authentication cookie is configured for secure transport.

The authentication system was tested by registering an account, logging
out, and logging back in with the same credentials. The RSA key
generation and persistence behavior was also tested by starting the
services without an existing keypair and then restarting the containers.
The auth server reused the persisted keys instead of generating a new
pair, and the application continued to run successfully.

## Objective 3 – WebSockets (Real-Time Multiplayer)

### Overview
Bunny Burrow is a real-time multiplayer 2D platformer powered by **Go WebSockets** (`github.com/gorilla/websocket`) and **Phaser 3**. Multiple players share the same room simultaneously and see each other's movement, jumping, shaman object placements, boops, and collisions live as they happen.

> **Authentication Note:** All players currently join as **guests** (choosing a bunny name and fur color). **Authenticated WebSocket connections** (requiring login and verifying a JWT during the WebSocket handshake so only authenticated players can join) will be implemented alongside **Objective 2**.

### Multiplayer Architecture & Features
- **Shared Space & Auto-Scaling Rooms:** Each room supports up to **8 players**. When a room fills up, a new room is automatically created for incoming players. The top HUD displays the player's current room and occupancy (e.g., `Room 1 (3/8)`).
- **10-Second Waiting Phase:** Whenever a room has players (`> 0` users), a 10-second waiting phase runs before Round 1 and between each round so players can gather and start together. If only 1 player is present when the 10 seconds end, the round starts anyway and any late joiner (`< 8` players) enters the same room.
- **Goroutine-Driven Room Loop:** Every active room runs its own dedicated Go goroutine (`app/rooms/room.go`) that processes joins, leaves, player state updates, collisions, item spawns/deletions, and 25 Hz world snapshots without blocking other rooms, shutting down cleanly when empty.
- **Real-Time Player Interactions:**
  - **Player Collisions:** Bunnies physically collide with each other in the shared world, with server-resolved collision bumps and Matter.js contact response.
  - **Hop-Boop (`F`):** Players can boop nearby bunnies to knock them back in real time.
  - **Per-Round Item Kit:** Every player gets **1 of each item** (`Plank`, `Crate`, `Mushroom`, `Wind Gust`, and `Deleter`) per round, synchronized live across all players in the room.
- **Continuous Random Map Rotation:** Each round randomly selects one of four themed maps (`Sunlit Meadow`, `Frosty Pine Ridge`, `Mushroom Cavern`, `Twilight Hollow`) and keeps starting new rounds indefinitely as long as at least one player remains in the room.
- **`ws://` and `wss://` Support:** The frontend automatically selects `ws:` over local HTTP (`http://localhost:8080`) and `wss:` over production HTTPS (`https://bunnyburrowgame.fun`), with WebSocket upgrade proxying configured in both `nginx/nginx.conf` and `nginx/nginx.prod.conf`.

### Folder Structure
- **Go Backend (`app/`)**
  - `app/main.go` — HTTP routes, `/ws` endpoint, and static file server.
  - `app/network/` — WebSocket connection upgrade, `readPump`/`writePump`, and JSON protocol (`client.go`, `messages.go`).
  - `app/rooms/` — 8-player room manager and per-room game loop goroutine (`manager.go`, `room.go`).
  - `app/game/` — Shared game types, map definitions/random picker, and player collision/boop math (`types.go`, `maps.go`, `collision.go`).
- **Frontend (`app/frontend/src/`)**
  - `app/frontend/src/network/socket.ts` — `ws`/`wss` WebSocket client.
  - `app/frontend/src/game/` — Phaser `GameScene.ts`, spatial audio (`audio.ts`), and textures (`textures.ts`).
  - `app/frontend/src/components/` — React UI components (`PhaserCanvas.tsx`, `ShamanBar.tsx`).
  - `app/frontend/src/types/game.ts` — Shared TypeScript protocol and map types.

---

## Objective 4 – Graphics and Interaction

### Features
- **Player Customization:** Players can enter a bunny name and choose their fur color.
- **Physics-Based Movement:** Matter.js handles movement, jumping, wall-jumping, gravity, and collisions.
- **Multiple Maps:** Four themed environments with different layouts and difficulty levels: Sunlit Meadow, Frosty Pine Ridge, Mushroom Cavern, and Twilight Hollow.
- **Carrot Collection:** Players must collect a golden carrot and bring it back to the stump nest to finish a round (any player with the carrot can enter the stump immediately).
- **Per-Round Items:** Every player gets 1 Plank, 1 Crate, 1 Mushroom, 1 Wind Gust, and 1 Deleter each round to place, rotate, or delete objects on the map.
- **Round System:** Rounds end when the timer expires or everyone reaches the burrow. A new random map is selected each round after a 10-second waiting lobby.
- **Visual and Audio Effects:** Includes themed parallax environments, animations, particle effects, interaction feedback, and spatial audio.

### Controls
| Key | Action |
|---|---|
| `A` / `D` (or Arrow keys) | Move |
| `W` / `Space` | Jump & Wall-Jump |
| `F` | Boop nearby bunnies |
| `1`–`5` | Select item |
| `Q` / `E` (or Mouse Wheel) | Rotate selected item |
| Mouse click | Use selected item (place / delete) |

## Graphics and Game Environment

The game features four distinct maps, each with its own theme, difficulty, and layout:

- **Sunlit Meadow:** A beginner-friendly environment with a grassy outdoor setting.
- **Frosty Pine Ridge:** A winter-themed environment with icy terrain.
- **Mushroom Cavern:** An underground environment with mushroom-themed scenery.
- **Twilight Hollow:** A more challenging environment designed around platforming and navigation.

Maps contain platforms, obstacles, a carrot objective, and a stump that serves as the destination. Each environment has its own background colors, terrain, and platform arrangement. The environment changes as players progress through rounds, keeping gameplay from becoming repetitive.

The game uses **parallax scrolling** to create a sense of depth. Background elements such as the sky, sun, distant hills, and foreground scenery move at different speeds as the camera follows the player.

Bunnies are represented using custom sprites with additional visual elements, including their names, held carrots, and interaction effects. Animations and particle effects are used to provide feedback when players jump, land, collect items, or interact with the environment.

## Gameplay Overview

Each player creates a bunny by entering a username and selecting a fur color. Players then enter a room containing other online players, or are placed in their own room if no other players are available.

When a round begins, each bunny receives one of each available building and interaction item. The goal is to collect the golden carrot and reach the stump nest before the other players.

Players can use their available objects to create obstacles, build platforms, or change the routes through the map. The Deleter can be used to remove objects that have already been placed. Players can also use the Boop ability to knock nearby bunnies backward and interfere with their progress.

The game uses Matter.js to handle the physical interactions between bunnies, platforms, and placed objects. This allows players to collide with one another and interact with the environment instead of simply moving through it.

Each round has a timer and a shared objective. Once the round ends, players enter a 10-second waiting period before the next round begins. A new map is randomly selected, and players are returned to their starting positions for another round.

## Audio and Spatial Feedback

Sounds are generated for several gameplay events, including:
- Bunny jumping and landing.
- Bouncing off objects.
- Using the Boop ability.
- Collecting the golden carrot.
- Entering the stump nest.
- Placing or interacting with objects.

The audio system also implements basic spatial audio. It calculates the distance and horizontal position of a sound relative to the local player's position. Sounds become quieter as their source moves farther away, while stereo panning makes sounds coming from the left or right side of the game world play through the corresponding speaker.

### Main Source Files

- `app/frontend/src/game/GameScene.ts` – Main Phaser game implementation. Handles map creation, player movement, Matter.js physics, collisions, camera movement, animations, item interactions, and gameplay events.
- `app/frontend/src/game/textures.ts` – Generates custom textures for bunnies, platforms, objects, and particle effects using the HTML Canvas 2D API.
- `app/frontend/src/game/audio.ts` – Implements procedural sound effects and spatial audio using the Web Audio API.
- `app/frontend/src/components/PhaserCanvas.tsx` – Creates and configures the Phaser game instance and connects it to the React application.
- `app/frontend/src/components/ShamanBar.tsx` – Provides the interface for selecting and rotating available items and displaying remaining item counts.
- `app/frontend/src/App.tsx` – Main React application that integrates the game canvas with the surrounding interface.
- `app/frontend/src/types/game.ts` – Contains TypeScript definitions for game data, including players, maps, items, and game messages.

