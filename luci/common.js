'use strict';
'require baseclass';
'require rpc';

function declare(method, params) {
	return rpc.declare({ object: 'fm350-gl.rpc', method: method, params: params || [], reject: true });
}

const calls = {
	status: declare('status'),
	config: declare('config'),
	logs: declare('logs'),
	save: declare('set_config', ['config']),
	at: declare('at', ['input']),
	connect: declare('connect'),
	disconnect: declare('disconnect')
};

function request(method, ...args) {
	return calls[method](...args).then(result => {
		if (result && result.error)
			throw new Error(result.error);
		return result;
	});
}

function table(headers, rows, renderCell) {
	return E('div', { 'style': 'overflow-x:auto' }, [
		E('table', { 'class': 'table' }, [
			E('tr', { 'class': 'tr table-titles' }, headers.map(value => E('th', { 'class': 'th' }, [value]))),
			...rows.map(row => E('tr', { 'class': 'tr' }, row.map(value =>
				renderCell?.(value) ?? E('td', { 'class': 'td' }, [value == null || value === '' ? '—' : value]))))
		])
	]);
}

function run(output, buttons, operation) {
	buttons.forEach(button => { button.disabled = true; });
	output.textContent = '处理中…';
	return Promise.resolve().then(operation).then(result => {
		output.textContent = result;
	}).catch(error => {
		output.textContent = error.message;
	}).finally(() => {
		buttons.forEach(button => { button.disabled = false; });
	});
}

return baseclass.extend({ request, table, run });
