BIN = browser-ruler
SCRIPT_INSTALL_PATH ?= $(HOME)/.local/bin
DESKTOP_INSTALL_PATH ?= $(HOME)/.local/share/applications
APP_NAME = BrowserRuler.app
APP_INSTALL_PATH ?= $(HOME)/Applications
LSREGISTER = /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
UNAME_S := $(shell uname -s)

.PHONY: default all clean
default: test

.PHONY: test
test: $(BIN)
	./$(BIN) -config ./sample-config.hcl https://duck.com/

$(BIN): *.go
	go build .

.PHONY: install
install: $(BIN)
	mkdir -p "$(SCRIPT_INSTALL_PATH)"
	mkdir -p "$(DESKTOP_INSTALL_PATH)"
	cp $(BIN) "$(SCRIPT_INSTALL_PATH)/$(BIN)"
	sed "s|{SCRIPT}|$(SCRIPT_INSTALL_PATH)/$(BIN)|" ./browserRuler.desktop > "$(DESKTOP_INSTALL_PATH)/browserRuler.desktop"

.PHONY: set-default
set-default:
	xdg-settings set default-web-browser browserRuler.desktop

.PHONY: install-hooks
install-hooks:
	pre-commit install --install-hooks

ifeq ($(UNAME_S),Darwin)

.PHONY: install-macos
install-macos: $(BIN)
	rm -rf "$(APP_INSTALL_PATH)/$(APP_NAME)"
	mkdir -p "$(APP_INSTALL_PATH)/$(APP_NAME)/Contents/MacOS"
	cp $(BIN) "$(APP_INSTALL_PATH)/$(APP_NAME)/Contents/MacOS/$(BIN)"
	cp ./macos/Info.plist "$(APP_INSTALL_PATH)/$(APP_NAME)/Contents/Info.plist"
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
