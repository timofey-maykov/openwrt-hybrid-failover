'use strict';
'require view';
'require uci';
'require rpc';
'require ui';
'require hybrid-failover.hf-ui as hfui';

var PKG = 'hybrid-failover';

var callListRoutes = rpc.declare({ object: 'hybrid-failover', method: 'list_routes' });

var LIST_TITLES = {
	russia_inside: _('В России'), russia_outside: _('За пределами России'), ukraine_inside: _('В Украине'),
	geoblock: _('Геоблокировка'), block: _('Блокировки'), porn: _('Для взрослых'), news: _('Новости'), anime: _('Аниме'), youtube: 'YouTube',
	hdrezka: 'HDRezka', tiktok: 'TikTok', google_ai: 'Google AI', google_play: 'Google Play', hodca: 'Hodca',
	discord: 'Discord', meta: 'Meta', twitter: 'Twitter', cloudflare: 'Cloudflare', cloudfront: _('CloudFront'),
	digitalocean: 'DigitalOcean', hetzner: 'Hetzner', ovh: 'OVH', telegram: 'Telegram', roblox: 'Roblox',
	netflix: 'Netflix', rocketleague: 'Rocket League'
};

var KIND_LABEL = {
	community: _('Сервис'),
	user: _('Из настроек секции'),
	local: _('Файлы из настроек секции'),
	user_list: _('Свой список')
};

var CSS = [
	'.hfs { max-width: 1280px; margin: 0 auto 28px; }',
	'.hfs-intro { font-size: 13px; opacity: .85; margin: 0 0 14px; line-height: 1.5; max-width: 900px; }',
	'.hfs-sec { margin-bottom: 22px; }',
	'.hfs-sec__head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin-bottom: 10px; }',
	'.hfs-sec__head h3 { margin: 0; font-size: 15px; font-weight: 700; flex: 1 1 auto; }',
	'.hfs-chans { display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 10px; margin-bottom: 12px; }',
	'.hfs-chan { border: 1px solid var(--border-color, rgba(127,127,127,.3)); border-left-width: 4px; border-radius: 8px; padding: 10px 12px; background: var(--cbi-section-background-color, rgba(127,127,127,.04)); }',
	'.hfs-chan--up { border-left-color: #3cba54; }',
	'.hfs-chan--down { border-left-color: #e74c3c; }',
	'.hfs-chan--na { border-left-color: #f0ad4e; }',
	'.hfs-chan__top { display: flex; align-items: center; justify-content: space-between; gap: 6px; }',
	'.hfs-chan__name { font-weight: 700; font-size: 13px; word-break: break-word; }',
	'.hfs-chan__rename { appearance: none; border: 0; background: transparent; cursor: pointer; opacity: .55; font-size: 13px; padding: 0 2px; color: inherit; }',
	'.hfs-chan__rename:hover { opacity: 1; }',
	'.hfs-chan__meta { font-size: 12px; opacity: .75; margin-top: 2px; }',
	'.hfs-load { margin-top: 8px; }',
	'.hfs-load__bar { height: 6px; border-radius: 3px; background: rgba(127,127,127,.18); overflow: hidden; }',
	'.hfs-load__bar span { display: block; height: 100%; background: #2980b9; border-radius: 3px; transition: width .3s; }',
	'.hfs-load__txt { font-size: 11px; opacity: .7; margin-top: 3px; }',
	'.hfs-chips { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 6px; }',
	'.hfs-chip { font-size: 11px; padding: 1px 6px; border-radius: 4px; background: rgba(41,128,185,.14); }',
	'.hfs-table td, .hfs-table th { vertical-align: middle; }',
	'.hf-page .hfs-table th:nth-child(2) { white-space:nowrap; }',
	'.hf-page .hfs-actions + details.hf-sheet { margin-top:12px; }',
	'.hf-page .hfs-table button.hfs-icon-btn { min-width:32px; min-height:32px; border-radius:6px; font-size:16px; color:var(--hf-ink,inherit); opacity:1 }',
	'@media (max-width:720px) { .hf-page .hfs-table button.hfs-icon-btn { min-width:44px; min-height:44px } }',
	'.hf-page .hfs-table button.hfs-icon-btn:hover { background:var(--hf-acc-soft); color:var(--hf-acc) }',
	'.hfs-table select { min-width: 150px; width: 100%; }',
	'@media (max-width:720px) { .hf-page .hfs-table.hf-stack tbody td:has(select) { grid-template-columns: minmax(0,1fr); gap: 4px; } }',
	'.hfs-table tr.hfs-row--changed { background: rgba(240,173,78,.10) !important; }',
	'.hfs-w { letter-spacing: 1px; font-size: 10px; color: #2980b9; white-space: nowrap; }',
	'.hfs-w i { opacity: .25; font-style: normal; }',
	'.hfs-kind { font-size: 11px; opacity: .7; }',
	'.hfs-now { font-size: 12px; white-space: nowrap; }',
	'.hfs-now--warn { color: #b8860b; }',
	'.hfs-now--bad { color: #c0392b; }',
	'.hfs-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; align-items: center; }',
	'.hfs-actions .hfs-spacer { flex: 1; }',
	'.hfs-warn { padding: 8px 12px; border-radius: 6px; background: rgba(240,173,78,.12); border: 1px solid rgba(240,173,78,.45); font-size: 12px; margin-bottom: 10px; }',
	'.hfs-icon-btn { appearance: none; border: 0; background: transparent; cursor: pointer; color: inherit; opacity: .6; padding: 0 4px; }',
	'.hfs-icon-btn:hover { opacity: 1; }',
	'.hfs-form label { display: block; font-size: 12px; font-weight: 600; margin: 10px 0 4px; }',
	'.hfs-form input, .hfs-form textarea, .hfs-form select { width: 100%; min-width: 0; max-width: 100%; box-sizing: border-box; }',
	'.hfs-form textarea { min-height: 110px; font-family: ui-monospace, monospace; font-size: 12px; }',
	'.hfs-form .hfs-help { font-size: 11px; opacity: .7; margin-top: 3px; }',
].join('\n');

function weightDots(w) {
	var n = Math.max(1, Math.min(5, Math.round(w / 2)));
	var out = [];
	for (var i = 0; i < 5; i++)
		out.push(i < n ? '●' : E('i', {}, '●'));
	return E('span', { 'class': 'hfs-w', 'title': _('Примерная доля трафика сервиса') }, out);
}

function fmtBytes(v) {
	var u = [_('Б'), _('КБ'), _('МБ'), _('ГБ'), _('ТБ')], i = 0;
	while (v >= 1024 && i < u.length - 1) {
		v /= 1024;
		i++;
	}
	return (v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)) + ' ' + u[i];
}

function slug(s) {
	var map = { а: 'a', б: 'b', в: 'v', г: 'g', д: 'd', е: 'e', ё: 'e', ж: 'zh', з: 'z', и: 'i', й: 'y', к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ф: 'f', х: 'h', ц: 'c', ч: 'ch', ш: 'sh', щ: 'sch', ы: 'y', э: 'e', ю: 'yu', я: 'ya' };
	s = String(s || '').toLowerCase().replace(/[а-яё]/g, function(c) { return map[c] || ''; });
	return s.replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 24);
}

function routeSectionName(section, key) {
	return ('lr_' + section + '_' + key).replace(/[^a-zA-Z0-9_]/g, '_');
}

function validSubnet(value) {
	var parts = value.split('/');
	if (parts.length > 2 || (parts.length === 2 && (!/^\d{1,2}$/.test(parts[1]) || +parts[1] > 32)))
		return false;
	var octets = parts[0].split('.');
	return octets.length === 4 && octets.every(function(o) {
		return /^(0|[1-9]\d{0,2})$/.test(o) && +o <= 255;
	});
}

function listText(name, key) {
	if (!name) return '';
	return [uci.get(PKG, name, key + '_text')].concat(uci.get(PKG, name, key) || []).filter(Boolean).join('\n');
}

function routeChanges(st) {
	var init = JSON.parse(st.initial);
	var changes = Object.create(null);
	Object.keys(Object.assign({}, init.lists, st.lists)).forEach(function(key) {
		var ch = st.lists[key] || 'auto';
		var down = ['auto', 'balance', 'direct', 'block'].indexOf(ch) < 0 ? st.onDown[key] || 'pool' : 'pool';
		if (!st.lists[key] || ch !== (init.lists[key] || 'auto') ||
			(ch !== 'auto' && down !== (init.onDown[key] || 'pool')))
			changes[key] = { channel: ch, down: down };
	});
	return changes;
}

return view.extend({
	handleSave: null,
	handleReset: null,

	load: function() {
		return Promise.all([
			uci.load(PKG),
			L.resolveDefault(callListRoutes(), null)
		]);
	},

	render: function(res) {
		var self = this;
		this.report = (hfui.unwrapData(res[1]) || {}).sections || (res[1] && res[1].sections) || [];
		this.state = Object.create(null);
		this.root = E('div', { 'class': 'hfs' });
		hfui.injectStyles(this.root);
		this.root.appendChild(E('style', { 'type': 'text/css' }, CSS));
		this.root.classList.add('hf-page');
		this.root.appendChild(hfui.pageHeader({
			title: _('Сервисы и каналы'),
			hint: _('Выберите канал и действие при его отказе. До применения действуют прежние правила.')
		}));
		this.root.appendChild(hfui.routeLookup());
		hfui.setChannelNames(hfui.channelNamesFrom(res[1]));
		window.addEventListener('beforeunload',function(ev) {
			if (self.applying || !self.root.isConnected || !self.pending()) return;
			ev.preventDefault();
			ev.returnValue = '';
		});
		if (!res[1] || res[1].ok === false || (res[1].data && res[1].data.ok === false)) {
			this.root.appendChild(hfui.buildErrorBanner(_('не удалось получить статус')));
			return this.root;
		}
		if (!this.report.length) {
			this.root.appendChild(E('div', { 'class': 'hfs-warn' }, _('Нет секций vpn или proxy с каналами. Добавьте секцию на вкладке «Маршрутизация».')));
			return this.root;
		}
		this.redraws = [];
		var count = E('span', {role:'status'});
		var bar = E('div',{'class':'hf-flex hf-sticky',hidden:''},[
			count,
			E('button',{type:'button','class':'btn cbi-button',click:function() {
				Object.values(self.state).forEach(function(st) { Object.assign(st,JSON.parse(st.initial)); });
				self.redraws.forEach(function(redraw) { redraw(); });
			}},_('Отмена')),
			E('button',{type:'button','class':'btn cbi-button cbi-button-apply',
				click:ui.createHandlerFn(this,'handleSaveApply')},_('Сохранить и применить'))
		]);
		this.refreshBar = function() {
			var n = self.pending();
			var changed = Object.keys(self.state).filter(function(k) { return Object.keys(routeChanges(self.state[k])).length; });
			count.textContent = _('Изменений — %d').format(n) + ' · ' + changed.join(', ');
			bar.hidden = n === 0;
		};
		this.report.forEach(function(sec) {
			sec.channels = sec.channels || [];
			sec.lists = sec.lists || [];
			sec.bindings = sec.bindings || [];
			self.root.appendChild(self.renderSection(sec));
		});
		this.root.appendChild(bar);
		return this.root;
	},

	pending: function() {
		var self = this;
		return Object.keys(this.state).reduce(function(total,k) { return total + Object.keys(routeChanges(self.state[k])).length; },0);
	},

	commit: function() {
		var self = this;
		return uci.save().then(function() {
			self.applying = true;
			return ui.changes.apply(true);
		}).catch(function(err) { self.applying = false; throw err; });
	},

	channelLabel: function(sec, id) {
		for (var i = 0; i < sec.channels.length; i++)
			if (sec.channels[i].id === id)
				return hfui.routeLabel(sec, sec.channels[i]);
		return id;
	},

	/* Desired channel per list, starting from what UCI has. */
	stateFor: function(sec) {
		if (this.state[sec.name])
			return this.state[sec.name];
		var st = { lists: Object.create(null), onDown: Object.create(null) };
		sec.lists.forEach(function(l) {
			st.lists[l.key] = l.channel || 'auto';
		});
		(sec.bindings || []).forEach(function(b) {
			(b.lists || []).forEach(function(k) {
				if (b.channel && b.channel !== 'auto' && st.onDown[k] == null)
					st.onDown[k] = b.on_down || 'pool';
			});
		});
		st.initial = JSON.stringify(st);
		this.state[sec.name] = st;
		return st;
	},

	renderSection: function(sec) {
		var self = this;
		var st = this.stateFor(sec);
		var box = E('div', { 'class': 'hfs-sec hf-ent-card' });

		var enabled = uci.get(PKG, sec.name, 'enabled');
		sec.disabled = sec.service_disabled || (!!enabled && !/^(1|yes|true)$/i.test(enabled));
		var warns = (sec.warnings || []).map(function(w) {
			var p = w.split(':');
			if (p[0] === 'missing_channel' && (sec.bindings || []).some(function(b) { return b.name === p[1] && b.on_down === 'tunnel'; }))
				return _('Привязка «%s» потеряла основной канал. Разрешены только резервные туннели.').format(p[1]);
			if (p[0] === 'missing_channel')
				return _('Привязка «%s» указывает на канал, которого больше нет. Ее списки сейчас идут через пул.').format(p[1]);
			if (p[0] === 'unknown_list')
				return _('В привязке «%s» есть список «%s», которого нет в секции.').format(p[1], p.slice(2).join(':'));
			if (p[0] === 'single_channel')
				return _('В секции один канал: привязки к каналу не разгрузят его. Добавьте ссылки в urltest или резервные каналы.');
			return w;
		});

		var table = E('table', { 'class': 'table hf-mon-table hfs-table' });
		var chansEl = E('div', { 'class': 'hfs-chans' });

		var search = E('input',{type:'search','class':'cbi-input-text','aria-label':_('Поиск сервиса'),placeholder:_('Сервис или домен…')});
		function filter() {
			var text = search.value.toLowerCase().trim();
			var found = 0;
			Array.from(table.tBodies[0].rows).forEach(function(row,i) {
				var l = sec.lists[i];
				if (!l) return;
				var name = l.kind === 'user_list' ? l.key.slice(5) : sec.name;
				var domains = l.kind === 'user_list' || l.kind === 'user' ? listText(name,l.kind === 'user' ? 'user_domains' : 'domains') : '';
				row.hidden = !!text && ![l.key,self.listTitle(l),domains].join(' ').toLowerCase().includes(text);
				if (!row.hidden) found++;
			});
			empty.hidden = !text || found > 0;
		}
		var empty = E('p',{role:'status',hidden:''},_('Сервисы не найдены'));
		search.addEventListener('input',filter);
		function refresh() {
			self.refreshBar();
			self.renderChannels(sec,chansEl);
		}
		function redraw() {
			self.renderTable(sec,table,refresh);
			filter();
			refresh();
		}
		redraw();

		box.appendChild(E('div', { 'class': 'hfs-sec__head' }, [
			E('h3', {}, [_('Секция'), ' ', E('span', { 'class': 'hf-mon-tag' }, sec.name)]),
			E('span', { 'class': 'hf-mon-chip' }, sec.type)
		]));
		if (sec.disabled)
			box.appendChild(hfui.pill((sec.service_disabled ? _('Hybrid Failover выключен') : _('Секция выключена')), 'plain'));
		warns.forEach(function(w) { box.appendChild(E('div', { 'class': 'hfs-warn' }, w)); });
		box.appendChild(E('div',{'class':'hf-flex'},[search]));
		box.appendChild(E('p', { 'class': 'hint' }, _('Режим «Только через туннели» сначала пробует выбранный канал, затем другие туннели. Без рабочего туннеля доступ к списку закрыт.')));
		box.appendChild(E('div', { 'class': 'hf-mon-table-wrap' }, table));
		box.appendChild(empty);
		this.redraws.push(redraw);
		box.appendChild(E('div', { 'class': 'hfs-actions' }, [
			E('button', {
				'type': 'button',
				'class': 'btn cbi-button',
				'title': _('Тяжелые сервисы раскладываются по разным живым каналам, быстрые каналы получают больше'),
				'click': function() {
					var sugg = sec.suggest || {};
					if (!Object.keys(sugg).length) {
						ui.addNotification(null, E('p', {}, _('Нужно хотя бы два живых канала.')), 'warning');
						return;
					}
					Object.keys(sugg).forEach(function(k) {
						if (st.onDown[k] === 'tunnel') return;
						st.lists[k] = sugg[k];
						if (!st.onDown[k])
							st.onDown[k] = 'pool';
					});
					redraw();
				}
			}, _('Распределить автоматически')),
			E('button', {
				'type': 'button',
				'class': 'btn cbi-button',
				'click': function() {
					Object.keys(st.lists).forEach(function(k) { if (st.onDown[k] !== 'tunnel') st.lists[k] = 'auto'; });
					redraw();
				}
			}, _('Все через пул')),
			E('button', {
				'type': 'button',
				'class': 'btn cbi-button cbi-button-add',
				'click': function() { self.editUserList(sec, null); }
			}, _('+ Свой список')),
		]));
		box.appendChild(E('details',{'class':'hf-sheet'},[E('summary',{},_('Каналы и нагрузка') + ' · ' + sec.channels.length),chansEl]));
		return box;
	},

	renderChannels: function(sec, el) {
		var self = this;
		var st = this.stateFor(sec);
		var total = 0, byCh = Object.create(null);
		sec.lists.forEach(function(l) {
			total += l.weight;
			var ch = st.lists[l.key] || 'auto';
			(byCh[ch] = byCh[ch] || { w: 0, lists: [] }).w += l.weight;
			byCh[ch].lists.push(l);
		});
		while (el.firstChild)
			el.removeChild(el.firstChild);
		sec.channels.forEach(function(c) {
			var state = sec.disabled || c.up == null ? 'na' : (c.up ? 'up' : 'down');
			var mine = byCh[c.id] || { w: 0, lists: [] };
			var pct = total ? Math.round(mine.w / total * 100) : 0;
			el.appendChild(E('div', { 'class': 'hfs-chan hfs-chan--' + state }, [
				E('div', { 'class': 'hfs-chan__top' }, [
					E('span', { 'class': 'hfs-chan__name' }, hfui.routeLabel(sec, c)),
					E('button', {
						'type': 'button',
						'class': 'hfs-chan__rename', 'aria-label':_('Переименовать канал') + ' ' + hfui.routeLabel(sec,c), 'title': _('Переименовать канал'),
						'click': function() { self.renameChannel(sec, c); }
					}, '✎')
				]),
				E('div', { 'class': 'hfs-chan__meta' }, [
					c.primary ? _('VPN-интерфейс') : (c.host || ''),
					' · ',
					state === 'up' ? (c.delay_ms ? c.delay_ms + ' ' + _('мс') : _('работает')) : (state === 'down' ? _('недоступен') : _('нет проверки')),
					c.active ? ' · ' + c.active + ' ' + _('соед.') : '',
					(c.rx || c.tx) ? ' · ↓' + fmtBytes(c.rx) + ' ↑' + fmtBytes(c.tx) : ''
				]),
				E('div', { 'class': 'hfs-load' }, [
					E('div', { 'class': 'hfs-load__bar' }, E('span', { 'style': 'width:' + pct + '%' })),
					E('div', { 'class': 'hfs-load__txt' }, sec.disabled ? (sec.service_disabled ? _('Hybrid Failover выключен') : _('Секция выключена')) : mine.lists.length ?
						_('Закреплено %d%% ожидаемой нагрузки').format(pct) : _('Списки не закреплены, работает в пуле'))
				]),
				E('div', { 'class': 'hfs-chips' }, mine.lists.map(function(l) {
					return E('span', { 'class': 'hfs-chip' }, self.listTitle(l));
				}))
			]));
		});
	},

	listTitle: function(l) {
		if (l.kind === 'community')
			return LIST_TITLES[l.key] || l.key;
		if (l.kind === 'user')
			return _('Свои домены и подсети');
		if (l.kind === 'local')
			return _('Локальные списки');
		return l.title || l.key.replace(/^user:/, '');
	},

	nowText: function(sec, l) {
		if (sec.disabled) return (sec.service_disabled ? _('Hybrid Failover выключен') : _('Секция выключена'));
		var b = null;
		(sec.bindings || []).forEach(function(x) {
			if ((x.lists || []).indexOf(l.key) >= 0 && !b)
				b = x;
		});
		if (!b || l.channel === 'auto')
			return E('span', { 'class': 'hfs-now' }, _('пул секции'));
		if (b.on_down === 'tunnel' && b.via === 'block')
			return E('span', { 'class': 'hfs-now hfs-now--bad' }, _('Нет доступных туннелей'));
		if (b.on_down === 'tunnel' && b.via === 'pool') {
			var spare = (sec.channels || []).find(function(c) { return c.tag === b.current; });
			return E('span', { 'class': 'hfs-now hfs-now--warn' }, _('Резервный туннель %s').format(spare ? this.channelLabel(sec, spare.id) : b.current));
		}
		if (b.missing && b.on_down !== 'tunnel')
			return E('span', { 'class': 'hfs-now hfs-now--warn' }, _('пул: канала нет'));
		switch (b.via) {
		case 'channel':
			return E('span', { 'class': 'hfs-now' }, '✓ ' + this.channelLabel(sec, b.channel));
		case 'pool':
			return E('span', { 'class': 'hfs-now hfs-now--warn' }, _('канал упал, идет через пул'));
		case 'direct':
			return E('span', { 'class': 'hfs-now' + (b.channel === 'direct' ? '' : ' hfs-now--warn') }, b.channel === 'direct' ? _('напрямую') : _('канал упал, идет напрямую'));
		case 'balance':
			return E('span', { 'class': 'hfs-now' }, _('по быстрым каналам'));
		case 'block':
			return E('span', { 'class': 'hfs-now hfs-now--bad' }, _('заблокировано'));
		}
		return E('span', { 'class': 'hfs-now' }, _('после применения'));
	},

	renderTable: function(sec, table, onChange) {
		var self = this;
		var st = this.stateFor(sec);
		var init = JSON.parse(st.initial);
		while (table.firstChild)
			table.removeChild(table.firstChild);
		table.appendChild(E('thead', {}, E('tr', {}, [
			E('th', {}, _('Список')),
			E('th', {}, _('Нагрузка')),
			E('th', {}, _('Канал')),
			E('th', {}, _('Если канал упал')),
			E('th', {}, _('Сейчас')),
			E('th', {}, '')
		])));
		var body = E('tbody');
		if (!sec.lists.length)
			body.appendChild(E('tr', {}, E('td', { 'colspan': 6, 'class': 'hf-mon-empty' },
				_('В секции нет списков. Включите сервисы на вкладке «Маршрутизация» или добавьте свой список.'))));
		sec.lists.forEach(function(l) {
			var cur = st.lists[l.key] || 'auto';
			var opts = [E('option', { 'value': 'auto' }, _('Пул (самый быстрый)'))];
			sec.channels.forEach(function(c) {
				opts.push(E('option', { 'value': c.id }, hfui.routeLabel(sec, c) + (c.up === false ? ' ' + _('(недоступен)') : '')));
			});
			opts.push(E('option', { 'value': 'balance' }, _('Делить по каналам')));
			opts.push(E('option', { 'value': 'direct' }, _('Напрямую, без туннеля')));
			opts.push(E('option', { 'value': 'block' }, _('Блокировать')));
			if (cur !== 'auto' && !sec.channels.some(function(c) { return c.id === cur; }) && ['balance', 'direct', 'block'].indexOf(cur) < 0)
				opts.push(E('option', { 'value': cur }, _('Удаленный канал %s').format(cur)));
			var sel = E('select', { 'class': 'cbi-input-select','aria-label':_('Канал') + ' · ' + self.listTitle(l) }, opts);
			sel.value = cur;
			var bound = sec.channels.some(function(c) { return c.id === cur; }) || (cur !== 'auto' && ['balance', 'direct', 'block'].indexOf(cur) < 0);
			var down = E('select', { 'class': 'cbi-input-select', 'aria-label':_('Если канал упал') + ' · ' + self.listTitle(l), 'disabled': bound ? null : '' }, [
				E('option', { 'value': 'pool' }, _('В пул секции')),
				E('option', { 'value': 'tunnel' }, _('Только через туннели')),
				E('option', { 'value': 'direct' }, _('Напрямую')),
				E('option', { 'value': 'block' }, _('Не пускать'))
			]);
			down.value = st.onDown[l.key] || 'pool';
			var summary = E('td');
			function preview() {
				var id = sel.value;
				var specific = !['auto','balance','block','direct'].includes(id);
				down.disabled = !specific;
				var changed = (init.lists[l.key] || 'auto') !== id || (specific && (init.onDown[l.key] || 'pool') !== down.value);
				summary.parentNode.classList.toggle('hfs-row--changed',changed);
				summary.replaceChildren(self.nowText(sec,l));
				if (!changed) return;
				var direct = id === 'direct' || (specific && down.value === 'direct') ||
					(id !== 'block' && (!specific || down.value === 'pool') && !/^(0|false|no)$/.test(uci.get(PKG,sec.name,'direct_when_down') || '1'));
				var name = sel.options[sel.selectedIndex].textContent;
				summary.appendChild(E('div',{'class':'hf-dim'},'→ ' + name + (specific ? ' · ' + hfui.fallbackText(down.value) : '') +
					' · ' + _('Прямой выход') + ' — ' + (direct ? _('Разрешён') : _('Запрещён'))));
			}
			sel.addEventListener('change', function() {
				st.lists[l.key] = sel.value;
				// A temporary switch to Auto must not weaken the previous fallback.
				down.value = st.onDown[l.key] || 'pool';
				preview();
				onChange();
			});
			down.addEventListener('change', function() {
				st.onDown[l.key] = down.value;
				preview();
				onChange();
			});
			var tools = '';
			if (l.kind === 'user_list')
				tools = E('span', {}, [
					E('button', { 'type': 'button', 'class': 'hfs-icon-btn', 'aria-label':_('Изменить') + ' ' + self.listTitle(l), 'title': _('Изменить'), 'click': function() { self.editUserList(sec, l); } }, '✎'),
					E('button', { 'type': 'button', 'class': 'hfs-icon-btn', 'aria-label':_('Удалить') + ' ' + self.listTitle(l), 'title': _('Удалить'), 'click': function() { self.deleteUserList(sec, l); } }, '✕')
				]);
			body.appendChild(E('tr', {}, [
				E('td', {}, E('div', {}, [E('div', { 'style': 'font-weight:600' }, self.listTitle(l)), E('div', { 'class': 'hfs-kind' }, KIND_LABEL[l.kind] || l.kind)])),
				E('td', {}, weightDots(l.weight)),
				E('td', {}, sel),
				E('td', {}, down),
				summary,
				E('td', { 'style': 'text-align:right;white-space:nowrap' }, tools)
			]));
			preview();
		});
		table.appendChild(body);
		hfui.labelTable(table);
	},

	// Only edit the affected keys. A hand-written route can also contain
	// lists that are currently absent from the report.
	writeRoutes: function(sec) {
		var changes = routeChanges(this.stateFor(sec));
		var reserved = Object.create(null);
		var reuse = Object.create(null);
		uci.sections(PKG, 'list_route', function(s) {
			var name = s['.name'];
			reserved[name] = true;
			if (s.section !== sec.name || !Array.isArray(s.lists) ||
				(s.enabled && !/^(1|yes|true)$/i.test(s.enabled)))
				return;
			var keep = s.lists.filter(function(k) { return !changes[k.trim()]; });
			if (keep.length === s.lists.length)
				return;
			if (keep.length) {
				uci.set(PKG, name, 'lists', keep);
				return;
			}
			var key = s.lists[0].trim();
			if (!reuse[key] && changes[key].channel !== 'auto')
				reuse[key] = name;
			else
				uci.remove(PKG, name);
		});
		Object.keys(changes).forEach(function(key) {
			var change = changes[key];
			if (change.channel === 'auto')
				return;
			var name = reuse[key];
			if (!name) {
				var base = routeSectionName(sec.name, key), i = 2;
				name = base;
				while (reserved[name] || uci.get(PKG, name))
					name = base + '_' + i++;
				reserved[name] = true;
				uci.add(PKG, 'list_route', name);
				uci.set(PKG, name, 'section', sec.name);
			}
			uci.set(PKG, name, 'lists', [key]);
			uci.set(PKG, name, 'channel', change.channel);
			uci.set(PKG, name, 'on_down', change.down);
		});
	},

	confirmPending: function() {
		return !this.pending() || confirm(_('При сохранении применятся и изменения в таблице сервисов. Продолжить?'));
	},

	renameChannel: function(sec, c) {
		if (!this.confirmPending()) return;
		var input = E('input', { 'class': 'cbi-input-text', 'value': c.name, 'maxlength': 40 });
		var self = this;
		hfui.showModal(_('Название канала'), [
			E('div', { 'class': 'hfs-form' }, [
				E('label', {}, _('Как показывать канал в интерфейсе и в боте')),
				input,
				E('div', { 'class': 'hfs-help' }, _('Название привязано к серверу и ключу, а не к позиции в списке, так что переживет перестановку ссылок.'))
			])
		], function() {
			var names = (uci.get(PKG, sec.name, 'channel_names') || []).filter(function(v) {
				return v.split('=')[0] !== c.id;
			});
			var v = input.value.trim().replace(/=/g, '-');
			if (v)
				names.push(c.id + '=' + v);
			uci.set(PKG, sec.name, 'channel_names', names.length ? names : null);
			return self.handleSaveApply();
		});
	},

	editUserList: function(sec, l) {
		if (!this.confirmPending()) return;
		var self = this;
		var existing = l ? l.key.replace(/^user:/, '') : null;
		var title = E('input', { 'class': 'cbi-input-text', 'placeholder': _('Например: Работа'), 'value': existing ? (uci.get(PKG, existing, 'title') || '') : '' });
		var domains = E('textarea', { 'class': 'cbi-input-textarea', 'placeholder': 'jira.example.com\ngitlab.example.com' },
			listText(existing, 'domains'));
		var subnets = E('textarea', { 'class': 'cbi-input-textarea', 'placeholder': '10.20.0.0/16\n203.0.113.7' },
			listText(existing, 'subnets'));
		var chOpts = [E('option', { 'value': 'auto' }, _('Пул (самый быстрый)'))].concat(sec.channels.map(function(c) {
			return E('option', { 'value': c.id }, hfui.routeLabel(sec, c));
		}), [E('option', { 'value': 'balance' }, _('Делить по каналам')), E('option', { 'value': 'direct' }, _('Напрямую')),
			E('option', { 'value': 'block' }, _('Блокировать'))]);
		var current = l ? (this.stateFor(sec).lists[l.key] || 'auto') : 'auto';
		if (!chOpts.some(function(opt) { return opt.value === current; }))
			chOpts.push(E('option', { 'value': current }, _('Удаленный канал %s').format(current)));
		var ch = E('select', { 'class': 'cbi-input-select' }, chOpts);
		ch.value = current;

		hfui.showModal(existing ? _('Изменить список') : _('Свой список'), [
			E('div', { 'class': 'hfs-form' }, [
				E('label', {}, _('Название')), title,
				E('label', {}, _('Домены')), domains,
				E('div', { 'class': 'hfs-help' }, _('По одному на строку или через пробел. Поддомены входят: example.com покрывает www.example.com.')),
				E('label', {}, _('Подсети и IP')), subnets,
				E('div', { 'class': 'hfs-help' }, _('CIDR или отдельные адреса IPv4.')),
				E('label', {}, _('Канал')), ch
			])
		], function() {
			var t = title.value.trim();
			if (!t || (!domains.value.trim() && !subnets.value.trim())) {
				ui.addNotification(null, E('p', {}, _('Нужны название и хотя бы один домен или подсеть.')), 'warning');
				return Promise.reject();
			}
			var bad = subnets.value.split(/[\s,;]+/).filter(function(x) {
				return x && x[0] !== '#' && !validSubnet(x);
			});
			if (bad.length) {
				ui.addNotification(null, E('p', {}, _('Не похоже на IPv4 или CIDR: %s').format(bad.join(', '))), 'warning');
				return Promise.reject();
			}
			var name = existing;
			if (!name) {
				name = 'ul_' + (slug(t) || 'list');
				var base = name, n = 2;
				while (uci.get(PKG, name))
					name = base + '_' + n++;
				uci.add(PKG, 'user_list', name);
			}
			uci.set(PKG, name, 'section', sec.name);
			uci.set(PKG, name, 'title', t);
			if (domains.value !== listText(name, 'domains')) {
				uci.unset(PKG, name, 'domains');
				uci.set(PKG, name, 'domains_text', domains.value.trim() || null);
			}
			if (subnets.value !== listText(name, 'subnets')) {
				uci.unset(PKG, name, 'subnets');
				uci.set(PKG, name, 'subnets_text', subnets.value.trim() || null);
			}
			var key = 'user:' + name;
			var st = self.stateFor(sec);
			if (!sec.lists.some(function(x) { return x.key === key; }))
				sec.lists.push({ key: key, title: t, kind: 'user_list', weight: 2, channel: 'auto' });
			st.lists[key] = ch.value;
			return self.handleSaveApply();
		}, { wide: true });
	},

	deleteUserList: function(sec, l) {
		if (!this.confirmPending()) return;
		var self = this;
		var name = l.key.replace(/^user:/, '');
		hfui.showModal(_('Удалить список'), [E('p', {}, _('Удалить список «%s» и его привязку?').format(self.listTitle(l)))], function() {
			var st = self.stateFor(sec);
			uci.remove(PKG, name);
			sec.lists = sec.lists.filter(function(x) { return x.key !== l.key; });
			delete st.lists[l.key];
			return self.handleSaveApply();
		});
	},

	handleSaveApply: function() {
		var self = this;
		this.report.forEach(function(sec) { self.writeRoutes(sec); });
		return self.commit();
	}
});
