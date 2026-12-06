'use strict';
'require view';
'require fm350gl.common as fm';

const fields = [
	['auto', '自动拨号与掉线重拨', 'checkbox', '随值守运行'],
	['usbPath', 'USB 物理路径', 'text', '只有一台模组时可留空，例如 3-1'],
	['wan', 'IPv4 接口名', 'text', '保存后自动创建 FM350-GL 接口'],
	['ipv6Wan', 'IPv6 接口名', 'text', '双栈或 IPv6 拨号时自动创建 DHCPv6 接口'],
	['cid', 'PDP 上下文 CID', 'number', '常用 1，范围 1–15', 1, 15],
	['apn', 'APN', 'text', '常见 cmnet、3gnet、ctnet。留空沿用模组当前 APN'],
	['pdp', 'PDP 类型', ['IP', 'IPV6', 'IPV4V6'], 'IPv4、IPv6 或双栈'],
	['interval', '巡检间隔（秒）', 'number', '范围 5–300', 5, 300],
	['retry', '重试初始间隔（秒）', 'number', '范围 5–300，失败后逐步延长', 5, 300],
	['prefix', 'IPv4 回退前缀长度', 'number', '模组未返回有效掩码时使用，常用 24', 1, 32],
	['gateway', 'IPv4 网关', 'text', '留空使用模组报告的网关'],
	['gatewayHost', 'IPv4 回退网关主机号', 'number', '模组未返回网关时按当前子网计算。0 表示关闭', 0, 255],
	['dns', 'IPv4 DNS', 'text', '留空使用模组报告的 DNS，多项以空格分隔'],
	['defaultRoute', '安装 IPv4 默认路由', 'checkbox', '其他 WAN 可通过接口跃点数区分']
];

return view.extend({
	load() {
		return fm.request('config').catch(error => ({ error: error.message }));
	},
	render(config) {
		if (config.error)
			return E('div', {}, [E('h2', {}, ['拨号管理']), E('p', { role: 'status' }, [config.error])]);
		const inputs = {};
		const rows = fields.map(([name, title, type, hint, min, max]) => {
			const id = 'fm350-' + name;
			const input = Array.isArray(type)
				? E('select', { id, class: 'cbi-input-select' }, type.map(value => E('option', { value }, [value])))
				: E('input', { id, type, class: type === 'checkbox' ? 'cbi-input-checkbox' : 'cbi-input-text', min, max });
			if (type === 'checkbox')
				input.checked = config[name];
			else
				input.value = config[name];
			inputs[name] = input;
			return E('div', { class: 'cbi-value' }, [
				E('label', { class: 'cbi-value-title', for: id }, [title]),
				E('div', { class: 'cbi-value-field' }, [input, E('div', { class: 'cbi-value-description' }, [hint])])
			]);
		});
		const output = E('p', { role: 'status' });
		const save = E('button', { type: 'submit', class: 'cbi-button cbi-button-save' }, ['保存配置']);
		const connect = E('button', { type: 'button', class: 'cbi-button cbi-button-action',
			click: () => fm.run(output, buttons, () => fm.request('connect').then(() => '已提交拨号，结果见状态总览和日志')) }, ['立即拨号']);
		const disconnect = E('button', { type: 'button', class: 'cbi-button cbi-button-negative',
			click: () => fm.run(output, buttons, () => fm.request('disconnect').then(() => '已断开，自动拨号已关闭')
				.finally(() => fm.request('config').then(result => { inputs.auto.checked = result.auto; }).catch(() => {})))
		}, ['断开并关闭自动拨号']);
		const buttons = [save, connect, disconnect];
		const form = E('form', { submit: event => {
			event.preventDefault();
			const config = {};
			for (const [name, , type] of fields) {
				const input = inputs[name];
				config[name] = type === 'checkbox' ? input.checked : type === 'number' ? input.valueAsNumber : input.value.trim();
			}
			return fm.run(output, buttons, () => fm.request('save', JSON.stringify(config)).then(() => '拨号和网络配置已应用'));
		}}, [E('div', { class: 'cbi-section' }, rows), E('div', { class: 'cbi-page-actions' }, [save, ' ', connect, ' ', disconnect]), output]);
		return E('div', {}, [E('h2', {}, ['拨号管理']), form]);
	},
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
