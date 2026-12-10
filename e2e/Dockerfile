# Playwright runner, pinned to the same version as the npm dep so the
# bundled browsers match. Self-contained: the suite drives the api over
# the compose network (BASE_URL=http://web:8080), it is not part of the
# served stack (profiles: [tools]).
FROM mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579

WORKDIR /e2e

COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY playwright.config.ts ./
COPY tests/ ./tests/

# Report lands here; bind-mounted to ./e2e/report on the host so the
# HTML report can be opened after a run.
RUN mkdir -p /e2e/report

ENV CI=1
CMD ["npx", "playwright", "test"]
