RCC ?= $(shell [ -x /usr/lib/qt6/rcc ] && echo /usr/lib/qt6/rcc || command -v rcc)
PREFIX ?= $(HOME)/.local
RM_HOST ?= root@10.11.99.1
OMARCHY_PLUGINS_DIR ?= $(HOME)/.config/omarchy/plugins

.PHONY: all test test-gui build-desktop build-gui build-tablet-rmpp build-tablet-rm2 install-desktop install-gui install-omarchy-plugin deploy-rmpp clean

all: build-desktop build-tablet-rmpp

test:
	go test -race -v ./...

test-gui:
	cd desktop && ./bin/test -V

build-desktop:
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/rmpad ./cmd/rmpad

build-gui:
	cd desktop && ./bin/build

build-tablet-rmpp:
	mkdir -p build/appload-rmpp/rmpad/backend
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/appload-rmpp/rmpad/backend/entry ./cmd/rmpad-tablet
	$(RCC) --binary -o build/appload-rmpp/rmpad/resources.rcc tablet-app/application.qrc
	cp tablet-app/manifest.json tablet-app/icon.png build/appload-rmpp/rmpad/

build-tablet-rm2:
	mkdir -p build/appload-rm2/rmpad/backend
	GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/appload-rm2/rmpad/backend/entry ./cmd/rmpad-tablet
	$(RCC) --binary -o build/appload-rm2/rmpad/resources.rcc tablet-app/application.qrc
	cp tablet-app/manifest.json tablet-app/icon.png build/appload-rm2/rmpad/

install-desktop: build-desktop
	install -Dm755 build/rmpad $(PREFIX)/bin/rmpad

install-gui: build-gui
	cmake --install desktop/build --prefix $(PREFIX)

install-omarchy-plugin:
	mkdir -p $(OMARCHY_PLUGINS_DIR)
	ln -sfn $(CURDIR)/omarchy-plugin/jadon.rmpad $(OMARCHY_PLUGINS_DIR)/jadon.rmpad

deploy-rmpp: build-tablet-rmpp
	ssh $(RM_HOST) 'mkdir -p /home/root/xovi/exthome/appload/rmpad/backend'
	scp build/appload-rmpp/rmpad/manifest.json build/appload-rmpp/rmpad/icon.png build/appload-rmpp/rmpad/resources.rcc $(RM_HOST):/home/root/xovi/exthome/appload/rmpad/
	scp build/appload-rmpp/rmpad/backend/entry $(RM_HOST):/home/root/xovi/exthome/appload/rmpad/backend/entry.new
	ssh $(RM_HOST) 'chmod 755 /home/root/xovi/exthome/appload/rmpad/backend/entry.new && mv -f /home/root/xovi/exthome/appload/rmpad/backend/entry.new /home/root/xovi/exthome/appload/rmpad/backend/entry'

clean:
	rm -rf build dist desktop/build
