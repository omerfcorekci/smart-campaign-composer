FROM node:24-slim
WORKDIR /e2e
COPY package.json package-lock.json ./
# Only the headless shell: the full Playwright image is about four times larger.
RUN npm ci && npx playwright install --with-deps --only-shell chromium
COPY . .
CMD ["npm", "test"]
