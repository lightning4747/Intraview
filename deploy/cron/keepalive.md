# Keep-Alive Cron Setup (Manual On-Demand Switch)

Both Render Free web services (`intraview-api` and `intraview-worker`) spin down after 15 minutes of inactivity, and Neon Free suspends compute after 5 minutes of inactivity (100 CU-hours/month limit).

**Default state: PAUSED.** Do not leave keep-alive cron jobs running 24/7, or Neon's free compute hours will be exhausted outside active usage windows.

## Setup in cron-job.org

Create two HTTP `GET` jobs in `cron-job.org` and leave both **disabled/paused** by default:

1. **Intraview API Keep-Alive**
   - URL: `https://<your-api-service>.onrender.com/healthz`
   - Method: `GET`
   - Schedule: every `12` minutes
   - Timeout: `30s`
   - Note: `/healthz` does not query PostgreSQL, so it keeps the Render API container warm without waking Neon compute unnecessarily. Use `/readyz` only if you intentionally want to keep Neon warm during a live demo.

2. **Intraview Worker Keep-Alive**
   - URL: `https://<your-worker-service>.onrender.com/healthz`
   - Method: `GET`
   - Schedule: every `12` minutes
   - Timeout: `30s`

## Operating Procedure

1. Before a demo or evaluation window, enable both jobs in `cron-job.org` and hit `POST /api/v1/interviews/warmup` (or load the dashboard) to wake both services.
2. Immediately disable both jobs when the active window ends.
