'use strict';
'require view';
'require fm350gl.common as fm';

const commands = [
	['AT', '检查 AT 端口'], ['ATI', '读取模组标识'], ['AT+CGMM', '读取型号'], ['AT+CGMR', '读取固件'],
	['AT+CPIN?', '查询 SIM 和 PIN 状态'], ['AT+GTUSBMODE?', '查询 USB 配置'], ['AT+COPS?', '读取当前运营商'],
	['AT+CEREG?', '查询 LTE / EPS 注册状态'], ['AT+C5GREG?', '查询 5GS 注册状态'],
	['AT+CSQ', '查询 RSSI 和误码率'], ['AT+CESQ', '查询 LTE 和 NR 信号编码'],
	['AT+GTCCINFO?', '查询服务小区与邻区'], ['AT+GTCAINFO?', '查询主载波与辅载波'],
	['AT+CGDCONT?', '列出 PDP 上下文'], ['AT+CGACT?', '查询 PDP 激活状态'],
	['AT+CGPADDR=1', '查询 CID 1 地址'], ['AT+CGCONTRDP=1', '读取 CID 1 的动态参数'],
	['AT+GTDNS=1', '读取 CID 1 的 DNS']
];

return view.extend({
	render() {
		const input = E('input', { id: 'fm350-at', class: 'cbi-input-text', value: 'AT', maxlength: 256, required: '', spellcheck: 'false' });
		const send = E('button', { class: 'cbi-button cbi-button-action', type: 'submit' }, ['发送']);
		const output = E('pre', { 'aria-live': 'polite', style: 'white-space:pre-wrap;overflow-wrap:anywhere' }, ['等待发送']);
		const form = E('form', { submit: event => {
			event.preventDefault();
			const value = input.value.trim();
			return fm.run(output, [send], () => fm.request('at', value).then(result =>
				['> ' + value, ...(result.lines || []), result.result].join('\n')));
		}}, [E('label', { for: 'fm350-at' }, ['命令 ']), input, ' ', send]);
		const presets = commands.map(([value, description]) => [
			E('button', { type: 'button', class: 'cbi-button', click: () => { input.value = value; input.focus(); } }, [value]),
			description
		]);
		return E('div', {}, [
			E('h2', {}, ['AT 命令']), E('div', { class: 'cbi-section' }, [form, output]),
			E('div', { class: 'cbi-section' }, [E('h3', {}, ['常见 AT 命令']), fm.table(['命令', '作用'], presets)])
		]);
	},
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
