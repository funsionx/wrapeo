FROM --platform=$BUILDPLATFORM node:26.13.1-bookworm-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts
COPY vite.config.ts tsconfig.json ./
COPY src ./src
RUN npm run build

FROM node:26.13.1-bookworm-slim
WORKDIR /app
ENV NODE_ENV=production HOST=0.0.0.0 PORT=3000
COPY --from=build /app/.output ./.output
COPY src/features/admin-session/provisioning.server.mjs ./src/features/admin-session/
COPY src/features/admin-session/api/password.server.mjs src/features/admin-session/api/config.server.mjs ./src/features/admin-session/api/
COPY scripts/start.mjs scripts/hash-password.mjs ./scripts/
USER node
EXPOSE 3000
CMD ["node", "scripts/start.mjs"]
