# Launch the dispatcher from this checkout. REPO is the target git checkout.
# PROFILE is an optional directory under templates/examples. When unset, the
# target repo overlay (`<repo>/.fedor`) or skill defaults apply.
PROFILE ?=
REPO ?=

.PHONY: dispatch-install dispatch-uninstall dispatch-status dispatch-daemon-status dispatch-foreground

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
