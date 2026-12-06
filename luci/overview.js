'use strict';
'require view';
'require poll';
'require fm350gl.common as fm';

function pairs(name, entries, renderCell) {
	return E('div', { 'class': 'cbi-section' }, [
		E('h3', {}, [name]),
		fm.table(['项目', '当前值'], entries, renderCell)
	]);
}

function bytes(value) {
	if (!Number.isFinite(value))
		return '';
	const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
	const index = Math.min(units.length - 1, Math.floor(Math.log(Math.max(value, 1)) / Math.log(1024)));
	return (value / 1024 ** index).toFixed(index ? 1 : 0) + ' ' + units[index];
}

const signalMetrics = {
	'LTE RSRP': ['4G 参考信号接收功率', -125, -80],
	'LTE RSRQ': ['4G 参考信号接收质量', -20, -5],
	'NR SS-RSRP': ['5G 同步信号接收功率', -125, -80],
	'NR SS-RSRQ': ['5G 同步信号接收质量', -20, -5],
	'NR SS-SINR': ['5G 同步信号信干噪比', -13, 26],
	'RSSI': ['接收信号强度', -115, -55]
};

// 将条带绘制为读数单元格的背景，覆盖单元格内边距。
function signalCell(signal) {
	if (typeof signal !== 'object' || signal === null)
		return null;

	const [, low, high] = signalMetrics[signal.name];
	const percent = Math.round(Math.min(1, Math.max(0, (signal.value - low) / (high - low))) * 100);
	const colors = { 1: '#e98484', 2: '#edc26a', 3: '#76cb9c' };
	const color = colors[signal.level] || '#b8bdc4';
	const level = { 1: '弱', 2: '中', 3: '强' }[signal.level];
	const reading = signal.value + ' ' + signal.unit;
	return E('td', {
		'class': 'td',
		'style': 'width:58%;color:#18212b;background:linear-gradient(to right, ' +
			color + ' ' + percent + '%, #c5c9ce ' + percent + '%)',
		'aria-label': level ? reading + '，信号' + level : reading
	}, [reading]);
}

function show(node, state) {
	const { device, wan, wan6, pdp, traffic } = state;
	const signalRows = (state.signals || []).filter(signal =>
		Object.hasOwn(signalMetrics, signal.name) && Number.isFinite(signal.value))
		.map(signal => [signalMetrics[signal.name][0], signal]);
	const addresses = values => values?.map(value => value.address + '/' + value.mask).join('、');
	const summary = [state.message, state.updated && new Date(state.updated).toLocaleTimeString(),
		state.retryAt && '下次尝试 ' + new Date(state.retryAt).toLocaleTimeString()].filter(Boolean).join(' · ');
	const cells = (state.cells || []).map(cell =>
		[cell.rat, cell.plmn, cell.tac, cell.station, cell.id, cell.channel, cell.pci, cell.band]);
	node.replaceChildren(
		E('p', { role: 'status' }, [summary]),
		pairs('模组信息', [
			['型号', state.model || device?.model], ['固件', state.firmware], ['SIM', state.sim],
			['USB', device ? [device.usb, device.id, device.speed && device.speed + ' Mbps'].filter(Boolean).join(' · ') : '未选中模组'],
			['AT 端口', device?.port], ['RNDIS 网卡', device?.nic],
			['发现的模组', (state.devices || []).map(item => item.id + ' (' + item.usb + ')').join('、')]
		]),
		pairs('网络信息', [
			['运营商', state.operator], ['拨号', state.active == null ? '未知' : state.active ? 'PDP 已激活' : 'PDP 未激活'],
			['载波聚合', state.ca], ['APN', pdp?.apn], ['模组 IP', [pdp?.ipv4, ...(pdp?.ipv6 || [])].filter(Boolean).join(' · ')],
			['网卡 IPv4', addresses(wan?.['ipv4-address'])], ['网卡 IPv6', addresses(wan6?.['ipv6-address'])],
			['IPv6 前缀', addresses(wan6?.['ipv6-prefix'])],
			['IPv4 网关', wan?.route?.find(route => route.target === '0.0.0.0' && route.mask === 0)?.nexthop || pdp?.gateway],
			['DNS', wan?.['dns-server']?.join('、') || pdp?.dns?.join('、')]
		]),
		pairs('信号强度', signalRows.length ? signalRows : [['信号读数', '暂无有效读数']], signalCell),
		pairs('数据传输', [
			['累计接收', bytes(traffic?.rx)], ['累计发送', bytes(traffic?.tx)],
			['接收速率', Number.isFinite(traffic?.rxRate) ? bytes(traffic.rxRate) + '/s' : ''],
			['发送速率', Number.isFinite(traffic?.txRate) ? bytes(traffic.txRate) + '/s' : '']
		]),
		E('div', { 'class': 'cbi-section' }, [E('h3', {}, ['服务小区']),
			cells.length ? fm.table(['制式', 'PLMN', 'TAC / LAC', 'LTE 宏站 eNB ID', '小区标识', '频点', 'PCI / PSC', '频段'], cells)
				: E('p', {}, ['暂无服务小区记录'])])
	);
}

return view.extend({
	render() {
		const status = E('div', {}, [E('p', {}, ['正在读取模组状态…'])]);
		const refresh = () => fm.request('status').then(result => show(status, result)).catch(error => {
			status.replaceChildren(E('p', { role: 'status' }, [error.message]));
		});
		poll.add(refresh, 5);
		refresh();
		return E('div', {}, [E('h2', {}, ['状态总览']), status]);
	},
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
