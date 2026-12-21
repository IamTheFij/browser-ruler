BIN = browser-ruler
UNAME_S := $(shell uname -s)

# Universal install settings.
SCRIPT_INSTALL_PATH ?= $(HOME)/.local/bin

# Linux install settings.
DESKTOP_INSTALL_PATH ?= $(HOME)/.local/share/applications
ICON_INSTALL_PATH ?= $(HOME)/.local/share/icons/hicolor
ICON_SIZES = 48 64 128 256 512

# macOS install settings.
APP_NAME = BrowserRuler.app
APP_INSTALL_PATH ?= $(HOME)/Applications
LSREGISTER = /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister

.PHONY: default all clean
default: test

.PHONY: test
test:
	go test ./...

.PHONY: demo
demo: $(BIN)
	./$(BIN) -config ./sample-config.hcl https://duck.com/

$(BIN): *.go
	go build .

.PHONY: install
install: $(BIN)
	mkdir -p "$(SCRIPT_INSTALL_PATH)"
	mkdir -p "$(DESKTOP_INSTALL_PATH)"
	cp $(BIN) "$(SCRIPT_INSTALL_PATH)/$(BIN)"
	sed "s|{SCRIPT}|$(SCRIPT_INSTALL_PATH)/$(BIN)|" ./browserRuler.desktop > "$(DESKTOP_INSTALL_PATH)/browserRuler.desktop"
	for size in $(ICON_SIZES); do \
		dir="$(ICON_INSTALL_PATH)/$$size"x$$size/apps; \
		mkdir -p "$$dir"; \
		cp ./linux/icons/$$size.png "$$dir/browserRuler.png"; \
	done

.PHONY: set-default
set-default:
	xdg-settings set default-web-browser browserRuler.desktop

.PHONY: install-hooks
install-hooks:
	pre-commit install --install-hooks

.PHONY: lint
lint:
	pre-commit run --all-files

ifeq ($(UNAME_S),Darwin)

.PHONY: install-macos
install-macos: $(BIN)
	./macos/build-app.sh "$(CURDIR)/$(BIN)" "$(APP_INSTALL_PATH)/$(APP_NAME)"
	$(LSREGISTER) -f "$(APP_INSTALL_PATH)/$(APP_NAME)"
	@echo "Installed $(APP_NAME) to $(APP_INSTALL_PATH)"
	@echo "Then choose it as your default browser in System Settings > Desktop & Dock."

.PHONY: set-default-macos
set-default-macos:
	@echo "macOS requires you to confirm the default browser yourself:"
	@echo "  1. Open System Settings > Desktop & Dock"
	@echo "  2. Choose 'Browser Ruler' under 'Default web browser'"
	@echo "If it is not listed, run 'make install-macos' first."

else

.PHONY: install-macos
install-macos:
	@echo "install-macos is only supported on macOS (detected: $(UNAME_S))" >&2
	@exit 1

.PHONY: set-default-macos
set-default-macos:
	@echo "set-default-macos is only supported on macOS (detected: $(UNAME_S))" >&2
	@exit 1

endif
