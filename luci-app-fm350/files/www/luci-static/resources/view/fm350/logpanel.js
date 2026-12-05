'use strict';
'require view';
'require rpc';

var callLogs = rpc.declare({ object: 'fm350', method: 'logs', params: ['lines'], expect: {} });

// 显示上限：超出自动移除旧行（只保留最近 N 行）
var MAX_LINES = 80;

function tailLines(text, n) {
	var arr = String(text || '').split('\n');
	while (arr.length > 0 && arr[arr.length - 1] === '')
		arr.pop();
	return arr.length > n ? arr.slice(arr.length - n).join('\n') : arr.join('\n');
}

var STYLE = E('style', {}, [
	'.fm350-log{max-height:340px;overflow:auto;border-radius:10px;padding:12px 14px;',
	' background:var(--code-background, rgba(20,24,30,.92));color:#d7e2ee;',
	' font-family:ui-monospace,Consolas,Menlo,monospace;font-size:.8rem;',
	' white-space:pre-wrap;word-break:break-all;line-height:1.6;}',
	'.fm350-logbar{display:flex;gap:8px;margin:0 0 10px;}'
].join('\n'));

return view.extend({
	render: function() {
		var pre1 = E('pre', { 'class': 'fm350-log' }, '加载中…');

		// 默认滚动到最新一行（底部）
		function scrollBottom(pre) {
			pre.scrollTop = pre.scrollHeight;
		}

		function refresh() {
			callLogs(MAX_LINES + 40).then(function(r) {
				pre1.textContent = tailLines(r.logs, MAX_LINES) || '（无 syslog 记录）';
				scrollBottom(pre1);
			}).catch(function(e) {
				pre1.textContent = /abort|Abort/i.test(String(e))
					? '请求被页面导航中断（属正常现象），点击"刷新"重试'
					: '获取失败: ' + e;
			});
		}

		function clearLogs() {
			pre1.textContent = '（已清除本页显示；系统日志本身保留，点击"刷新"可重新载入）';
		}

		var bar1 = E('div', { 'class': 'fm350-logbar' }, [
			E('button', { 'class': 'btn primary' }, '刷新'),
			E('button', { 'class': 'btn' }, '清除显示')
		]);
		bar1.children[0].addEventListener('click', refresh);
		bar1.children[1].addEventListener('click', clearLogs);

		refresh();

		return E('div', { 'class': 'cbi-section' }, [
			E('h3', {}, '运行日志（logread · fm350）'),
			E('p', { 'class': 'muted' }, '旧 → 新排列（最新在底部），仅显示最近 ' + MAX_LINES + ' 行，打开即滚动到最新行'),
			bar1,
			pre1,
			STYLE
		]);
	}
});
