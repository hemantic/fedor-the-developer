# Launch the dispatcher from this checkout. REPO is the target git checkout.
# PROFILE is a directory under templates/examples (the first one is zetique).
PROFILE ?= zetique
REPO ?=

.PHONY: dispatch-install dispatch-uninstall dispatch-status dispatch-daemon-status dispatch-foreground dispatch-fleet dispatch-dashboard

dispatch-install: ## Install launchd (macOS) or systemd --user (Linux) for REPO
	PROFILE="$(PROFILE)" REPO="$(REPO)" bash scripts/dispatch-launch.sh install

dispatch-uninstall: ## Remove the service installed for REPO
	PROFILE="$(PROFILE)" REPO="$(REPO)" bash scripts/dispatch-launch.sh uninstall

dispatch-status: ## Print dispatcher status for REPO
	PROFILE="$(PROFILE)" REPO="$(REPO)" bash scripts/dispatch-launch.sh status

dispatch-daemon-status: ## Print service-unit status for REPO
	PROFILE="$(PROFILE)" REPO="$(REPO)" bash scripts/dispatch-launch.sh daemon-status

dispatch-foreground: ## Run the daemon in the foreground (no service manager)
	PROFILE="$(PROFILE)" REPO="$(REPO)" bash scripts/dispatch-launch.sh foreground

dispatch-fleet: ## Machine-wide status for every installed dispatcher (no REPO)
	bash scripts/dispatch-launch.sh fleet

dispatch-dashboard: ## Live web dashboard for every dispatcher on this machine (no REPO)
	bash scripts/dispatch-launch.sh dashboard
