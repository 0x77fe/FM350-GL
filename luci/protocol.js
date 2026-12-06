'use strict';
'require network';

return network.registerProtocol('fm350', {
	getI18n() {
		return _('Fibocom FM350-GL');
	},

	// 使用 netifd 上报的 RNDIS 网口显示链路状态。
	getIfname() {
		return this._ubus('l3_device');
	},

	getDevice() {
		return this.getL3Device();
	},

	isFloating() {
		return true;
	},

	isVirtual() {
		return true;
	},

	containsDevice(ifname) {
		const device = this.getIfname();
		return device != null && network.getIfnameOf(ifname) === device;
	}
});
