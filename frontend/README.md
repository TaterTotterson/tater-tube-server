# Tater Tube Server dashboard

For installation and settings, see the [Server quick start](../README.md#quick-start).
For dashboard development, run the Go backend and Vite in two terminals.

## Develop locally

Use Go 1.26 and Node.js 24. From the repository root, build the dashboard once
and start a local backend on port 8080.

```bash
make build-frontend
go run ./cmd/tater-tube-server serve --config ./config.yaml
```

From a second terminal at the repository root, start Vite.

```bash
cd frontend
npm run dev
```

Open `http://localhost:5173`. Vite reloads on edits and forwards `/api` and
`/sabnzbd` requests to `http://localhost:8080`. Use your local server
configuration while developing.

## Build and check changes

| Command from `frontend/` | What it does |
| --- | --- |
| `npm ci` | Install the dependencies pinned in the lockfile |
| `npm run build` | Type-check and compile the dashboard into `dist/` |
| `npx biome check ./src` | Inspect style and lint results |
| `npm run check` | Run the repository's Biome script, which rewrites files and applies fixes |

For a local Docker image or native macOS package, follow the relevant build
guide. [Docker](../docker/README.md#build-locally) ·
[macOS](../macos/TaterTubeServer/README.md#local-build)
