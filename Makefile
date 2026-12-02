# Go: nix-go clashes with a homebrew GOROOT here, so prefer homebrew's. Override with `make GO=...`.
GO ?= $(if $(wildcard /opt/homebrew/bin/go),/opt/homebrew/bin/go,go)

.PHONY: build web test e2e screenshots install-skill icons

build: web
	$(GO) build -o mrdash .

web:
	cd web && { [ -d node_modules ] || npm install --no-audit --no-fund; } && npm run build

test:
	$(GO) test ./...
	node --test web/src/*.test.js e2e/fake-gitlab.test.mjs

# End-to-end: builds the frontend and the binary, then Playwright drives mrdash against a fake GitLab.
# Never touches the real GitLab, ~/.config or ~/.local/state (see e2e/harness.mjs).
e2e: build
	cd e2e && { [ -d node_modules ] || npm install --no-audit --no-fund; } && npx playwright install chromium && npx playwright test

# One PNG per view, light and dark, from the fake GitLab fixtures, into docs/screenshots/.
# Run after every UI change and commit the PNGs with it.
# The agent skill, for Claude Code everywhere: a symlink, so a pull updates it.
install-skill:
	mkdir -p $(HOME)/.claude/skills
	@if [ -e $(HOME)/.claude/skills/mrdash ] && [ ! -L $(HOME)/.claude/skills/mrdash ]; then echo "$(HOME)/.claude/skills/mrdash exists and is not a symlink: move it away first"; exit 1; fi
	ln -sfn $(CURDIR)/.claude/skills/mrdash $(HOME)/.claude/skills/mrdash
	@echo "skill linked: $(HOME)/.claude/skills/mrdash -> $(CURDIR)/.claude/skills/mrdash"

screenshots: build
	cd e2e && { [ -d node_modules ] || npm install --no-audit --no-fund; } && npx playwright install chromium && node screenshots.mjs

# Favicon (32 and 16 px) and the header mark into web/public/, from assets/favicon-flat.png and
# assets/logo-3d.png. Run after replacing a logo PNG, then make build and commit.
icons:
	./scripts/icons.sh
