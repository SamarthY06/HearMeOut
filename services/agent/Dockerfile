# AI Companion agent — LiveKit agent worker (speech-to-speech via OpenAI Realtime).
FROM python:3.11-slim

WORKDIR /app
RUN pip install --no-cache-dir --upgrade pip

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY companion.py .

# `start` runs the agent worker (connects to LiveKit, waits for AI rooms).
CMD ["python", "companion.py", "start"]
