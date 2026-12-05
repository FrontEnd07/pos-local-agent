APP := odoo-pos-agent
VERSION ?= 0.6.0
DIST := dist

.PHONY: build test deb usb clean

build:
	go build -trimpath -ldflags "-s -w" -o $(DIST)/$(APP) ./cmd/$(APP)

test:
	go test ./...

deb: build
	mkdir -p $(DIST)/pkg/DEBIAN $(DIST)/pkg/usr/local/bin $(DIST)/pkg/usr/share/odoo-pos-agent $(DIST)/pkg/lib/systemd/system $(DIST)/pkg/etc/sudoers.d
	cp $(DIST)/$(APP) $(DIST)/pkg/usr/local/bin/$(APP)
	mkdir -p $(DIST)/pkg/usr/local/sbin
	install -m 0755 network/pos-lan-helper $(DIST)/pkg/usr/local/sbin/pos-lan-helper
	cp config.example.json $(DIST)/pkg/usr/share/odoo-pos-agent/
	cp systemd/odoo-pos-agent.service $(DIST)/pkg/lib/systemd/system/
	cp systemd/pos-lan-recovery.service $(DIST)/pkg/lib/systemd/system/
	install -m 0440 debian/odoo-pos-agent.sudoers $(DIST)/pkg/etc/sudoers.d/odoo-pos-agent
	sed 's/^Version:.*/Version: $(VERSION)/' debian/control > $(DIST)/pkg/DEBIAN/control
	sed 's/\r$$//' debian/postinst > $(DIST)/pkg/DEBIAN/postinst
	chmod 0755 $(DIST)/pkg/DEBIAN/postinst
	dpkg-deb --build $(DIST)/pkg $(DIST)/$(APP)_$(VERSION)_amd64.deb

usb: deb
	rm -rf $(DIST)/POS-Agent
	mkdir -p $(DIST)/POS-Agent
	cp $(DIST)/$(APP)_$(VERSION)_amd64.deb $(DIST)/POS-Agent/
	cp ../usb/install.sh $(DIST)/POS-Agent/install.sh
	cp ../usb/Установить\ POS\ Agent.desktop $(DIST)/POS-Agent/Установить\ POS\ Agent.desktop
	cp ../kiosk/start-odoo-pos-kiosk.sh $(DIST)/POS-Agent/start-odoo-pos-kiosk.sh
	cp ../usb/README-RU.txt $(DIST)/POS-Agent/README-RU.txt
	chmod 0755 $(DIST)/POS-Agent/install.sh $(DIST)/POS-Agent/start-odoo-pos-kiosk.sh
	chmod 0755 $(DIST)/POS-Agent/Установить\ POS\ Agent.desktop

clean:
	rm -rf $(DIST)
