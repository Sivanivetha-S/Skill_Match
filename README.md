# SkillMatch AI

AI-powered resume-to-job matching and skill gap analysis. Upload a PDF resume, paste a job description, and get an evidence-based skill comparison, an explainable match score and a learning roadmap.

Stack: React + Vite + Tailwind CSS, Go (`net/http`), SQLite (`modernc.org/sqlite`), Google Gemini REST API, JWT.

Design: see [docs/SYSTEM_DESIGN.md](docs/SYSTEM_DESIGN.md).

## Status

| Area | Status |
|---|---|
| Frontend setup (Vite, React, Tailwind) | Done |
| Backend setup, config, `/health` | Done |
| SQLite connection, migrations, schema (6 tables) | Done, tested |
| JSON/error helpers, input validation, request logging, CORS | Done, tested |
| Authentication, resume upload, AI analysis, roadmap, reports, UI pages | Not started |

## Run the backend

```powershell
cd backend
go run ./cmd/server          # listens on :8080 (override with $env:PORT)
```

Check it: `http://localhost:8080/health` returns `{"database":"up","status":"ok"}`.

Settings come from environment variables (see `backend/.env.example`):
`PORT` (default `8080`), `DATABASE_PATH` (default `./data/skillmatch.db`) and
`CORS_ALLOWED_ORIGINS` (default: the Vite dev server on port 5173).
Migrations in `backend/internal/database/migrations/` run automatically at start-up and are safe to repeat.

## Run the backend tests

```powershell
cd backend
go test ./... -count=1
```

## Run the frontend

```powershell
cd frontend
npm install
npm run dev                  # http://localhost:5173
```
