# syntax=docker/dockerfile:1

FROM python:3.11-slim AS builder

WORKDIR /build
RUN python -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt

FROM python:3.11-slim

RUN useradd --create-home --uid 10001 --shell /usr/sbin/nologin worker

WORKDIR /app
COPY --from=builder /opt/venv /opt/venv
COPY app ./app
COPY start.sh ./start.sh
RUN chmod +x ./start.sh

ENV PATH="/opt/venv/bin:$PATH" \
    PYTHONUNBUFFERED=1

USER worker
EXPOSE 8000
CMD ["./start.sh"]
