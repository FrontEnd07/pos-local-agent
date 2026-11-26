APP := odoo-pos-agent
VERSION ?= 0.4.2
DIST := dist

.PHONY: build test deb clean

build:
	go build -trimpath -ldflags "-s -w" -o $(DIST)/$(APP) ./cmd/$(APP)

test:
	go test ./...

deb: build
	mkdir -p $(DIST)/pkg/DEBIAN $(DIST)/pkg/usr/local/bin $(DIST)/pkg/usr/share/odoo-pos-agent $(DIST)/pkg/lib/systemd/system $(DIST)/pkg/etc/sudoers.d
	cp $(DIST)/$(APP) $(DIST)/pkg/usr/local/bin/$(APP)
	cp config.example.json $(DIST)/pkg/usr/share/odoo-pos-agent/
	cp systemd/odoo-pos-agent.service $(DIST)/pkg/lib/systemd/system/
	cp debian/odoo-pos-agent.sudoers $(DIST)/pkg/etc/sudoers.d/odoo-pos-agent
	chmod 0440 $(DIST)/pkg/etc/sudoers.d/odoo-pos-agent
	sed 's/^Version:.*/Version: $(VERSION)/' debian/control > $(DIST)/pkg/DEBIAN/control
	sed 's/\r$$//' debian/postinst > $(DIST)/pkg/DEBIAN/postinst
	chmod 0755 $(DIST)/pkg/DEBIAN/postinst
	dpkg-deb --build $(DIST)/pkg $(DIST)/$(APP)_$(VERSION)_amd64.deb

clean:
	rm -rf $(DIST)
