# Analysis-plane worker: LiveKit STT agent + ingest client + self-hosted LLM
# moderation (one model, served in a separate container). Build context:
# services/analysis
FROM python:3.12-slim

WORKDIR /app
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

# Optional real speech-to-text (faster-whisper / CTranslate2). Enable with
#   docker build --build-arg WITH_WHISPER=true
# Off by default so the base image stays light (mock STT path).
ARG WITH_WHISPER=false
COPY requirements-whisper.txt .
RUN if [ "$WITH_WHISPER" = "true" ]; then \
        pip install --no-cache-dir -r requirements-whisper.txt; \
    fi

COPY . .

EXPOSE 8090
# Serves the LiveKit webhook + /moderate + health endpoints.
CMD ["uvicorn", "app.agent:app", "--host", "0.0.0.0", "--port", "8090"]
