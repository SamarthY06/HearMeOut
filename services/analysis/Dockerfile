# Analysis-plane worker: LiveKit STT agent (mock STT) + ingest client + cloud
# (OpenAI) moderation over an OpenAI-compatible endpoint. Build context:
# services/analysis
FROM python:3.12-slim

WORKDIR /app
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY . .

EXPOSE 8090
# Serves the LiveKit webhook + /moderate + health endpoints.
CMD ["uvicorn", "app.agent:app", "--host", "0.0.0.0", "--port", "8090"]
