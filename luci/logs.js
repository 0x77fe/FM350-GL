'use strict';
'require view';
'require poll';
'require fm350gl.common as fm';

return view.extend({
	render() {
		const filter = E('select', { id: 'fm350-log-level', class: 'cbi-input-select' }, [
			E('option', { value: '' }, ['全部']), E('option', { value: 'info' }, ['信息']), E('option', { value: 'warn' }, ['警告'])
		]);
		const output = E('div', { 'class': 'cbi-section' }, [E('p', {}, ['正在读取日志…'])]);
		let events = [];
		const show = () => {
			const rows = events.filter(event => !filter.value || event.level === filter.value).map(event =>
				[new Date(event.time).toLocaleString(), event.level === 'warn' ? '警告' : '信息', event.message]);
			output.replaceChildren(rows.length ? fm.table(['时间', '级别', '事件'], rows) : E('p', {}, ['暂无匹配日志']));
		};
		filter.addEventListener('change', show);
		const refresh = () => fm.request('logs').then(result => { events = result.events || []; show(); }).catch(error => {
			output.replaceChildren(E('p', { role: 'status' }, [error.message]));
		});
		poll.add(refresh, 5);
		refresh();
		return E('div', {}, [E('h2', {}, ['日志']), E('label', { for: 'fm350-log-level' }, ['级别 ']), filter, ' ',
			E('button', { type: 'button', class: 'cbi-button', click: refresh }, ['刷新']), output]);
	},
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
