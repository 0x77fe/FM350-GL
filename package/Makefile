include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-fm350-gl
PKG_VERSION:=1.0.0
PKG_RELEASE:=2

include $(INCLUDE_DIR)/package.mk

define Package/luci-app-fm350-gl
  SECTION:=luci
  CATEGORY:=LuCI
  TITLE:=Fibocom FM350-GL management
  DEPENDS:=@TARGET_x86_64 +luci-base +rpcd +rpcd-mod-luci +uhttpd +uhttpd-mod-ubus +ubus +uci +netifd +procd +jshn +jsonfilter +firewall4 +odhcp6c +odhcpd-ipv6only +kmod-usb-serial-option +kmod-usb-net-rndis
endef

define Package/luci-app-fm350-gl/description
  Fibocom FM350-GL modem daemon, network protocol, rpcd integration and LuCI interface.
endef

define Package/luci-app-fm350-gl/conffiles
/etc/config/fm350_gl
endef

define Package/luci-app-fm350-gl/postinst
#!/bin/sh
if [ -z "$${IPKG_INSTROOT}" ]; then
	/etc/init.d/rpcd reload
fi
endef

define Build/Prepare
	$(INSTALL_DIR) $(PKG_BUILD_DIR)
	$(CP) ./src/*.go ./src/go.mod $(PKG_BUILD_DIR)/
endef

define Build/Compile
	cd $(PKG_BUILD_DIR) && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 GOTOOLCHAIN=local GOPROXY=off go build -trimpath -ldflags="-s -w" -o fm350-gl .
endef

define Package/luci-app-fm350-gl/install
	$(INSTALL_DIR) $(1)/usr/sbin $(1)/etc/config $(1)/etc/init.d $(1)/lib/netifd/proto $(1)/usr/libexec/rpcd
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/fm350-gl $(1)/usr/sbin/fm350-gl
	$(INSTALL_CONF) ./src/openwrt/fm350_gl $(1)/etc/config/fm350_gl
	$(INSTALL_BIN) ./src/openwrt/fm350-gl $(1)/etc/init.d/fm350-gl
	$(INSTALL_BIN) ./src/openwrt/fm350-gl-network $(1)/usr/libexec/fm350-gl-network
	$(INSTALL_BIN) ./src/openwrt/fm350 $(1)/lib/netifd/proto/fm350.sh
	$(INSTALL_BIN) ./src/openwrt/fm350-gl.rpc $(1)/usr/libexec/rpcd/fm350-gl.rpc

	$(INSTALL_DIR) $(1)/usr/share/luci/menu.d $(1)/usr/share/rpcd/acl.d
	$(INSTALL_DATA) ./src/luci/menu.json $(1)/usr/share/luci/menu.d/luci-app-fm350-gl.json
	$(INSTALL_DATA) ./src/luci/acl.json $(1)/usr/share/rpcd/acl.d/luci-app-fm350-gl.json

	$(INSTALL_DIR) $(1)/www/luci-static/resources/protocol $(1)/www/luci-static/resources/fm350gl
	$(INSTALL_DIR) $(1)/www/luci-static/resources/view/fm350-gl
	$(INSTALL_DATA) ./src/luci/protocol.js $(1)/www/luci-static/resources/protocol/fm350.js
	$(INSTALL_DATA) ./src/luci/common.js $(1)/www/luci-static/resources/fm350gl/common.js
	$(INSTALL_DATA) ./src/luci/overview.js ./src/luci/at.js ./src/luci/dial.js ./src/luci/logs.js $(1)/www/luci-static/resources/view/fm350-gl/
endef

$(eval $(call BuildPackage,luci-app-fm350-gl))
