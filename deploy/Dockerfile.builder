FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY package.json package-lock.json .npmrc ./
RUN npm ci
COPY . .
ARG PROGRAM_COMMIT=development
RUN printf '%s\n' "$PROGRAM_COMMIT" > PROGRAM_COMMIT && npx quartz plugin install \
    && groupadd -g 10002 quartz-build && useradd -u 10002 -g 10002 -M quartz-build \
    && chown -R 10002:10002 /app \
    && git config --system --add safe.directory /vault
USER 10002:10002
ENV NODE_OPTIONS=--max-old-space-size=1100
RUN node deploy/warm-builder.mjs
CMD ["node", "deploy/build-notes.mjs"]
