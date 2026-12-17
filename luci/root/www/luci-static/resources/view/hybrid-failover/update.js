'use strict';
'require view';
'require rpc';
'require ui';
'require poll';
'require hybrid-failover.hf-ui as hfui';

// Update Hybrid Failover from its GitHub releases. The check and the install
// run in the core binary (hybrid-failover update ...); the install runs
// detached because it restarts rpcd, so this page follows it by polling
// update_status and simply keeps trying while rpcd is away.

var callStatus = rpc.declare({ object: 'hybrid-failover', method: 'update_status' });
var callCheck = rpc.declare({ object: 'hybrid-failover', method: 'update_check' });
var callApply = rpc.declare({ object: 'hybrid-failover', method: 'update_apply' });

function withRpcTimeout(seconds, fn) {
	var prev = L.env.rpctimeout;
	L.env.rpctimeout = seconds;
	return Promise.resolve().then(fn).finally(function() {
		if (prev == null)
			delete L.env.rpctimeout;
		else
			L.env.rpctimeout = prev;
	});
}

function dataOf(res) {
	if (res && res.data != null)
		return res.data;
	return res || {};
}

function fmtDate(s) {
	if (!s)
		return '';
	var d = new Date(s);
	return isNaN(d.getTime()) ? s : d.toLocaleString();
}

var STEPS = [ 'start', 'release', 'manifest', 'download', 'install', 'restart', 'done' ];

var stepNames = {
	start: _('запуск'),
	release: _('поиск релиза'),
	manifest: _('чтение списка пакетов'),
	download: _('скачивание'),
	install: _('установка пакетов'),
	restart: _('перезапуск служб'),
	done: _('готово')
};

function cmpVersion(a, b) {
	var pa = String(a || '').replace(/^v/, '').split(/[.-]/);
	var pb = String(b || '').replace(/^v/, '').split(/[.-]/);
	for (var i = 0; i < Math.max(pa.length, pb.length); i++) {
		var x = parseInt(pa[i] || '0', 10), y = parseInt(pb[i] || '0', 10);
		if (isNaN(x) || isNaN(y))
			return 0;
		if (x !== y)
			return x > y ? 1 : -1;
	}
	return 0;
}

// Release notes come from GitHub. Build a small Markdown subset directly as
// DOM nodes. Never interpret the release body as HTML or load remote embeds.
function noteLink(raw) {
	if (!/^https?:\/\/[^\s/\\]/i.test(raw))
		return null;
	try {
		var url = new URL(raw);
		return url.username || url.password ? null : url.href;
	} catch (_) {
		return null;
	}
}

function noteInline(text, depth) {
	var nodes = [], pos = 0;
	// Bound nesting and keep code spans literal, including Markdown inside them.
	if (depth >= 4)
		return [document.createTextNode(text)];
	var tokens = /\\([\\`*_[\]])|`([^`\n]+)`|!?\[([^\]\n]+)\]\(((?:[^\s()]|\([^\s()]*\))+)\)|\*\*([^*\n]+)\*\*|\*([^*\n]+)\*|<((?:https?):\/\/[^\s<>]+)>/gi;
	var m;
	while ((m = tokens.exec(text)) !== null) {
		if (m.index > pos)
			nodes.push(document.createTextNode(text.slice(pos, m.index)));
		if (m[1])
			nodes.push(document.createTextNode(m[1]));
		else if (m[2])
			nodes.push(E('code', {}, [document.createTextNode(m[2])]));
		else if (m[4] || m[7]) {
			var href = noteLink(m[4] || m[7]);
			var label = [document.createTextNode(m[3] || m[7])];
			nodes.push(href ? E('a', { href: href, target: '_blank', rel: 'noopener noreferrer' }, label) : label[0]);
		}
		else
			nodes.push(E(m[5] ? 'strong' : 'em', {}, noteInline(m[5] || m[6], depth + 1)));
		pos = tokens.lastIndex;
	}
	if (pos < text.length)
		nodes.push(document.createTextNode(text.slice(pos)));
	return nodes;
}

function releaseNotes(body) {
	var lines = String(body).replace(/\r\n?/g, '\n').split('\n');
	var blocks = [], paragraph = [], list = null;
	function flush() {
		if (paragraph.length)
			blocks.push(E('p', {}, noteInline(paragraph.join(' '), 0)));
		paragraph = [];
		if (list) {
			blocks.push(E(list.tag, list.attrs, list.items.map(function(item) {
				return E('li', {}, noteInline(item, 0));
			})));
			list = null;
		}
	}

	for (var i = 0; i < lines.length; i++) {
		var line = lines[i].trim(), m;
		if (!line)
			flush();
		else if (/^```/.test(line)) {
			flush();
			var code = [];
			while (++i < lines.length && lines[i].trim() !== '```')
				code.push(lines[i]);
			blocks.push(E('pre', {}, [E('code', {}, [document.createTextNode(code.join('\n'))])]));
		}
		else if ((m = /^(#{1,6})\s+(.+)$/.exec(line))) {
			flush();
			var level = m[1].length;
			blocks.push(E('h' + Math.min(6, Math.max(4, level + 1)), {}, noteInline(m[2], 0)));
		}
		else if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(line)) {
			flush();
			blocks.push(E('hr'));
		}
		else if (/^>\s+/.test(line)) {
			flush();
			blocks.push(E('blockquote', {}, noteInline(line.slice(1).trim(), 0)));
		}
		else if ((m = /^(?:[-+*]|(\d{1,9})[.)])\s+(.+)$/.exec(line))) {
			var tag = m[1] ? 'ol' : 'ul';
			if (!list || list.tag !== tag) {
				flush();
				list = { tag: tag, attrs: m[1] ? { start: m[1] } : {}, items: [] };
			}
			list.items.push(m[2]);
		}
		else if (list && /^\s/.test(lines[i]))
			list.items[list.items.length - 1] += ' ' + line;
		else {
			if (list)
				flush();
			paragraph.push(line);
		}
	}
	flush();
	return E('div', { 'class': 'hf-notes' }, blocks);
}

var UPDATE_CSS = [
	'.hf-steps { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }',
	'.hf-steps li { display: flex; align-items: center; gap: 10px; font-size: 13px; color: var(--hf-muted); padding: 4px 0; }',
	'.hf-steps li::before { content: ""; width: 10px; height: 10px; border-radius: 50%; border: 2px solid var(--hf-line); flex: none; }',
	'.hf-steps li.hf-steps--done { color: inherit; } .hf-steps li.hf-steps--done::before { background: var(--hf-ok); border-color: var(--hf-ok); }',
	'.hf-steps li.hf-steps--now { color: inherit; font-weight: 700; } .hf-steps li.hf-steps--now::before { border-color: var(--hf-acc); background: var(--hf-acc-soft); }',
	'.hf-steps li.hf-steps--fail { color: var(--hf-bad); font-weight: 700; } .hf-steps li.hf-steps--fail::before { background: var(--hf-bad); border-color: var(--hf-bad); }',
	'.hf-page .hf-notes { max-width: 104ch; font: inherit; font-size: 14px; line-height: 1.6; overflow-wrap: anywhere; white-space: normal; }',
	'.hf-page .hf-notes > * { margin: 0; }',
	'.hf-page .hf-notes > * + * { margin-top: .85em; }',
	'.hf-page .hf-notes :is(h4,h5,h6) { padding: 0; border: 0; font-size: 1.05em; font-weight: 700; line-height: 1.4; color: inherit; }',
	'.hf-page .hf-notes > * + :is(h4,h5,h6) { margin-top: 1.4em; }',
	'.hf-page .hf-notes :is(h4,h5,h6) + * { margin-top: .45em; }',
	'.hf-page .hf-notes :is(p,li) { font: inherit; color: inherit; }',
	'.hf-page .hf-notes ul { list-style: disc outside; } .hf-page .hf-notes ol { list-style: decimal outside; }',
	'.hf-page .hf-notes :is(ul,ol) { padding: 0; padding-inline-start: 1.5em; }',
	'.hf-page .hf-notes li { display: list-item; list-style: inherit; margin: 0; padding-inline-start: .2em; }',
	'.hf-page .hf-notes li + li { margin-top: .4em; }',
	'.hf-page .hf-notes li::marker { color: var(--hf-acc); }',
	'.hf-page .hf-notes a { color: var(--hf-acc); text-decoration: underline; text-underline-offset: .2em; }',
	'.hf-page .hf-notes a:hover { text-decoration-thickness: 2px; }',
	'.hf-page .hf-notes blockquote { border-inline-start: 3px solid var(--hf-acc); padding: .3em 1em; }',
	'.hf-page .hf-notes hr { border: 0; border-top: 1px solid var(--hf-line); }',
	'.hf-page .hf-notes :is(pre,code) { background: var(--hf-surface); color: inherit; border-radius: 5px; font: 13px/1.5 var(--hf-mono); white-space: pre-wrap; }',
	'.hf-page .hf-notes pre { padding: .8em 1em; border: 1px solid var(--hf-line); }',
	'.hf-page .hf-notes :not(pre) > code { padding: .1em .3em; }'

].join('\n');

return view.extend({
	handleSaveApply: null,
	handleSave: null,
	handleReset: null,

	_status: null,
	_polling: false,

	load: function() {
		var self = this;
		self._verified = null;
		return callStatus().then(dataOf).then(function(s) {
			if (!s.state || s.state.state !== 'done') return s;
			return hfui.rpc.status('').then(function(res) {
				var d = dataOf(res);
				if (res.ok !== false && d.ok !== false && d.nft_ok != null)
					self._verified = d;
			}).catch(function() { self._verified = null; }).then(function() { return s; });
		}).catch(function() { return {}; });
	},

	state: function() {
		var s = this._status || {};
		var chk = s.check || null;
		var newer = chk && chk.latest && s.installed && cmpVersion(chk.latest, s.installed) > 0;
		var ahead = chk && chk.latest && s.installed && cmpVersion(s.installed, chk.latest) > 0;
		return {
			s: s,
			chk: chk,
			st: s.state || { state: 'idle' },
			available: !!(chk && !chk.error && chk.available && newer),
			ahead: !!ahead
		};
	},

	renderPills: function() {
		var x = this.state();
		var pills = [ hfui.pill(_('Установлена %s').format(x.s.installed || '?'), 'plain') ];
		if (x.st.state === 'running')
			pills.push(hfui.pill(_('Идёт обновление'), 'warn'));
		else if (!x.chk)
			pills.push(hfui.pill(_('Обновления ещё не проверялись'), ''));
		else if (x.chk.error)
			pills.push(hfui.pill(_('Не удалось проверить'), 'bad'));
		else if (x.available)
			pills.push(hfui.pill(_('Есть обновление до %s').format(x.chk.latest), 'warn'));
		else
			pills.push(hfui.pill(_('Последняя версия'), 'ok'));
		return pills;
	},

	renderInfo: function() {
		var x = this.state();
		var chk = x.chk, st = x.st;
		var panels = [];

		var latest;
		if (!chk)
			latest = _('ещё не проверялось');
		else if (chk.error)
			latest = E('span', { 'style': 'color:var(--hf-bad);' }, chk.error);
		else
			latest = (chk.latest || '?') + (chk.published_at ? ', ' + fmtDate(chk.published_at) : '');

		var note = '';
		if (x.ahead)
			note = E('p', { 'class': 'hf-panel__sub', 'style': 'margin-top:12px;' },
				_('Установлена версия новее, чем при последней проверке. Нажмите «Проверить обновления», чтобы узнать свежие данные.'));

		panels.push(hfui.panel(_('Версии'), _('Пакеты берутся из релизов на GitHub. Ставятся только пакеты для этого роутера, каждый файл сверяется с контрольной суммой. Настройки сохраняются.'), [
			hfui.kvList([
				[ _('Установлена'), x.s.installed || '?' ],
				[ _('Последняя на GitHub'), latest ],
				chk && chk.checked_at ? [ _('Проверено'), new Date(chk.checked_at * 1000).toLocaleString() ] : null
			]),
			note
		]));

		if (st.state && st.state !== 'idle') {
			var cur = STEPS.indexOf(st.step);
			if (st.state === 'done')
				cur = STEPS.length;
			var steps = E('ul', { 'class': 'hf-steps' }, STEPS.filter(function(k) { return k !== 'done'; }).map(function(k, i) {
				var cls = '';
				if (i < cur)
					cls = 'hf-steps--done';
				else if (i === cur)
					cls = st.state === 'failed' ? 'hf-steps--fail' : 'hf-steps--now';
				return E('li', { 'class': cls }, stepNames[k]);
			}));
			var matches = !!st.to && !!x.s.installed && String(st.to).replace(/^v/,'') === String(x.s.installed).replace(/^v/,'');
			var title = st.state === 'running' ? _('Идёт обновление') :
				st.state === 'done' ? (matches ? _('Обновление до %s установлено').format(st.to) : _('Не удалось подтвердить установку %s').format(st.to || '?')) :
				_('Обновление не удалось');
			// Keep package names and errors, but use translated labels for progress.
			var message = st.message || '';
			if (st.state === 'done')
				message = '';
			else if (st.state === 'running' && st.step !== 'download' && st.step !== 'install')
				message = stepNames[st.step] || message;
			panels.push(hfui.panel(title, message, [
				E('progress', { 'aria-label':_('Этапы установки'), max:STEPS.length-1, value:Math.min(STEPS.length-1,Math.max(0,cur)), style:'width:100%' }),
				steps,
				st.state === 'done' ? hfui.kvList([
					[_('Установлена'), x.s.installed || '?'],
					[_('Состояние после обновления'), hfui.buildStatusPill(hfui.overallState(this._verified))],
					[_('Сейчас через'), this._verified && hfui.proxyRunning(this._verified) && !hfui.selectedChannelDown(this._verified) ? hfui.tagTitle(hfui.activeChannelTag(this._verified),this._verified) : '—']
				]) : '',
				(st.log && st.log.length) ? E('details', { 'class': 'hf-details' }, [
					E('summary', {}, _('Журнал')),
					E('pre', { 'class': 'hf-result hf-result--info' }, st.log.join('\n'))
				]) : ''
			]));
		}

		if (chk && chk.latest && chk.notes)
			panels.push(hfui.panel(_('Что нового в %s').format(chk.latest), '', [
				releaseNotes(chk.notes)
			], { wide: true }));

		return E('div', { 'class': 'hf-panels' }, panels);
	},

	refresh: function() {
		var info = document.getElementById('hf-update-info');
		if (info)
			info.replaceChildren(this.renderInfo());
		if (this._header)
			this._header.setPills(this.renderPills());
		var x = this.state();
		var running = x.st.state === 'running';
		var btnApply = document.getElementById('hf-update-apply');
		var btnCheck = document.getElementById('hf-update-check');
		if (btnApply) {
			btnApply.style.display = x.available ? '' : 'none';
			btnApply.disabled = running;
			btnApply.textContent = x.available ? _('Обновить до %s').format(x.chk.latest) : _('Обновить');
		}
		if (btnCheck)
			btnCheck.disabled = running;
	},

	startPolling: function() {
		var self = this;
		if (this._polling)
			return;
		this._polling = true;
		var tick = function() {
			return callStatus().then(dataOf).then(function(s) {
				var state = s.state && s.state.state;
				if (!s.installed || ['running', 'done', 'failed'].indexOf(state) < 0)
					return;
				self._status = s;
				self.refresh();
				if (state !== 'running') {
					poll.remove(tick);
					self._polling = false;
					if (state === 'done') {
						ui.addNotification(null, E('p', {}, _('Hybrid Failover обновлён до %s. Страница перезагрузится.').format(s.state.to || '')), 'info');
						window.setTimeout(function() { location.reload(); }, 3000);
					}
				}
			}).catch(function() {
				// rpcd restarts during the install; keep waiting.
			});
		};
		poll.add(tick, 2);
	},

	handleCheck: function() {
		var self = this;
		return withRpcTimeout(100, function() { return callCheck(); }).then(function(res) {
			var check = dataOf(res);
			if (!res || (res.ok === false && !check.error) || !(check.latest || check.error))
				throw new Error(check.output || _('Ошибка'));
			return callStatus();
		}).then(dataOf).then(function(s) {
			if (!s.installed || !s.check)
				throw new Error(s.output || s.error || _('Ошибка'));
			self._status = s;
			self.refresh();
			var chk = s.check || {};
			if (chk.error)
				ui.addNotification(null, E('p', {}, _('Не удалось проверить: %s').format(chk.error)), 'danger');
		}).catch(function(err) {
			ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
		});
	},

	handleApply: function() {
		var self = this;
		var s = this._status || {};
		var to = s.check ? s.check.latest : '';
		if (!confirm(_('Установить Hybrid Failover %s? Службы будут перезапущены, связь с роутером может пропасть на несколько секунд.').format(to)))
			return Promise.resolve();
		return callApply().then(dataOf).then(function(r) {
			if (r.started !== true) {
				ui.addNotification(null, E('p', {}, _('Обновление не запущено: %s').format(r.error || r.output || _('Ошибка'))), 'danger');
				return;
			}
			self._status.state = { state: 'running', step: 'start' };
			self.refresh();
			self.startPolling();
		}).catch(function(err) {
			ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
		});
	},

	render: function(status) {
		var self = this;
		this._status = status || {};
		this._header = hfui.pageHeader({
			title: _('Обновление Hybrid Failover'),
			pills: this.renderPills(),
			actions: [
				E('button', {
					'id': 'hf-update-check',
					'class': 'btn cbi-button cbi-button-action',
					'click': ui.createHandlerFn(this, 'handleCheck')
				}, _('Проверить обновления')),
				E('button', {
					'id': 'hf-update-apply',
					'class': 'btn cbi-button cbi-button-apply',
					'style': 'display:none;',
					'click': ui.createHandlerFn(this, 'handleApply')
				}, _('Обновить'))
			]
		});
		var node = E('div', { 'class': 'hf-page hf-mon' }, [
			E('style', { 'type': 'text/css' }, UPDATE_CSS),
			this._header,
			E('div', { 'id': 'hf-update-info', 'aria-live':'polite' }, this.renderInfo())
		]);
		hfui.injectStyles(node);
		window.setTimeout(function() {
			self.refresh();
			if (self._status.state && self._status.state.state === 'running')
				self.startPolling();
		}, 0);
		return node;
	}
});
