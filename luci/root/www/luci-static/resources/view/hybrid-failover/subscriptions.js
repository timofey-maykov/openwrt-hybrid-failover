'use strict';
'require view';
'require form';
'require uci';
'require rpc';
'require ui';
'require hybrid-failover.hf-ui as hfui';
'require hybrid-failover.hf-setup as hfsetup';

var refresh = rpc.declare({object:'hybrid-failover',method:'subscription_refresh'});

function bytes(n) {
	var units = [_('Б'),_('КБ'),_('МБ'),_('ГБ'),_('ТБ')], i = 0;
	while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
	return n.toLocaleString(undefined,{ maximumFractionDigits:2 }) + ' ' + units[i];
}

// subscriptionStatusNode renders what the last refresh learned about each
// subscription: the panel's title, servers, expiry and errors, plus where to
// renew. With nothing configured it says where a subscription can be obtained.
function subscriptionStatusNode(st) {
	if (!st || typeof st !== 'object')
		return E('span', { 'class': 'hf-muted' }, _('Статус подписок недоступен: обновите core.'));
	var box = E('div', { 'class': 'hf-subs' });
	var sources = Array.isArray(st.sources) ? st.sources : [];
	if (!st.configured) {
		box.appendChild(E('div', {}, _('Подписок нет.')));
		if (st.partner_url)
			box.appendChild(E('div', { 'style': 'margin-top:6px' }, [
				_('Нет своего сервера?'), ' ',
				E('a', { 'href': st.partner_url, 'target': '_blank', 'rel': 'noopener' }, _('PulseVPN выдаёт ссылку подписки')),
				', ', _('роутер читает её как есть.')
			]));
		return box;
	}
	if (st.stale) {
		box.appendChild(E('p',{},_('Состав подписок изменился. Обновите данные.')));
		return box;
	}
	if (!st.refreshed) {
		box.appendChild(E('div', {}, _('Ещё не обновлялись: нажмите «Обновить подписки».')));
		return box;
	}
	sources.forEach(function(src, i) {
		var parts = [];
		if (src.title) parts.push(src.title);
		if (src.used != null) parts.push(_('Использовано') + ' ' + bytes(src.used));
		if (src.total > 0) parts.push(_('Лимит') + ' ' + bytes(src.total));
		if (src.servers) parts.push(_('серверов: %d').format(src.servers));
		if (src.expire) {
			var exp = new Date(src.expire * 1000);
			var days = Math.floor((exp.getTime() - Date.now()) / 86400000);
			parts.push(days < 0 ? _('закончилась %s').format(exp.toLocaleDateString()) : _('до %s (%d дн.)').format(exp.toLocaleDateString(), days));
		}
		var row = E('div', { 'class':'hf-sheet', 'style': 'padding:14px' }, [ E('span', {}, (i + 1) + '. ' + (parts.join(' · ') || src.url)) ]);
		if (/^https?:\/\//i.test(src.support_url || ''))
			row.appendChild(E('a', { 'href': src.support_url, 'target': '_blank', 'rel': 'noopener', 'style': 'margin-left:8px' }, _('Продлить или спросить')));
		if (src.error)
			row.appendChild(E('div', { 'class': 'hf-bad', 'style': 'font-size:12px' }, '⚠ ' + (hfsetup.errorText(src.error) || src.error)));
		box.appendChild(row);
	});
	if (st.last_success) box.appendChild(E('p',{},_('Последнее успешное обновление') + ' · ' + new Date(st.last_success).toLocaleString()));
	if (st.history && st.history.length) {
		box.appendChild(E('details',{'class':'hf-sheet'},[E('summary',{},_('История обновлений')),
			hfui.wrapTable(E('table',{'class':'hf-mon-table'},[
				E('thead',{},E('tr',{},[_('Время'),_('Состояние'),_('Каналы')].map(function(t){return E('th',{},t);}))),
				E('tbody',{},st.history.map(function(h){
					return E('tr',{},[E('td',{},new Date(h.at).toLocaleString()),E('td',{},h.ok ? _('Готово') : _('Ошибка')),E('td',{},h.ok ? String(h.applied) : '—')]);
				}))
			]))]));
	}
	if (st.applied || st.excluded)
		box.appendChild(E('div', {}, _('Добавлено каналов: %d; исключено по словам: %d').format(st.applied || 0, st.excluded || 0)));
	if (st.error)
		box.appendChild(E('div', { 'class': 'hf-bad', 'style': 'margin-top:4px' }, _('Последнее обновление не удалось: %s').format(hfsetup.errorText(st.error) || st.error)));
	else if (st.updated_at)
		box.appendChild(E('div', { 'class': 'hf-muted', 'style': 'font-size:12px;margin-top:4px' }, _('Обновлено: %s').format(new Date(st.updated_at).toLocaleString())));
	return box;
}

return view.extend({
	load:function() {
		return Promise.all([uci.load('hybrid-failover'),L.resolveDefault(hfui.rpc.subscriptionStatus(),null)]);
	},
	render:function(loaded) {
		var m = new form.Map('hybrid-failover');
		var st = m.section(form.NamedSection,'settings','settings',_('Настройки подписок')), o;
		o = st.option(form.DynamicList, 'subscription_urls', _('Ссылки на подписки'));
		o.placeholder = 'https://…';
		var hidden = new Map();
		o.cfgvalue = function(sectionid) {
			return L.toArray(uci.get('hybrid-failover', sectionid, 'subscription_urls')).map(function(raw, index) {
				if (!/^vpn:\/\//i.test(raw)) return raw;
				var choice = /#hf=([a-z]{2}),(awg|vless)(?:,[2-7])?$/.exec(raw);
				var label = 'Amnezia #' + (index + 1) + (choice ? ' · ' + choice[1].toUpperCase() + ' · ' + choice[2].toUpperCase() : '') + ' •••';
				hidden.set(label, raw);
				return label;
			});
		};
		o.write = function(sectionid, value) {
			var urls = L.toArray(value).map(function(v) { return hidden.get(v) || String(v).trim(); }).filter(function(v, i, all) { return v && all.indexOf(v) === i; });
			if (urls.length)
				uci.set('hybrid-failover', sectionid, 'subscription_urls', urls);
			else
				uci.unset('hybrid-failover', sectionid, 'subscription_urls');
		};
		o.validate = function(sectionid, value) {
			var valid = L.toArray(value).every(function(v) {
				v = String(v).trim();
				if (!v || hidden.has(v)) return true;
				try {
					var url = new URL(v);
					return (url.protocol === 'http:' || url.protocol === 'https:') && !!url.hostname;
				} catch (e) { return false; }
			});
			return valid || _('Укажите полный адрес подписки с http:// или https://');
		};
		o.description = _('Для ключа vpn:// нажмите «Добавить Amnezia Premium».') + ' ' + _('Каналы из подписки добавляются в основную секцию. Для VPN включите резервные каналы. Для работы только через подписку выберите «Через прокси-каналы» и «Несколько ссылок, работает самая быстрая».');

		o = st.option(form.DynamicList, 'subscription_exclude_keywords', _('Исключить серверы по словам'));
		o.placeholder = _('Например: Россия');
		o.description = _('Сервер не добавляется, если его название содержит хотя бы одно из этих слов или фраз. Регистр не учитывается. Фильтр применяется при обновлении подписки; каналы, добавленные вручную, остаются. Если исключены все серверы, текущие каналы сохраняются и появляется ошибка.');
		o.rmempty = true;

        [
            ['subscription_user_agent', _('Клиент подписки (User-Agent)'), _('Автоматический подбор')],
            ['subscription_hwid', _('ID устройства (HWID)'), _('Автоматически, постоянный ID роутера')],
            ['subscription_device_os', _('Операционная система клиента'), 'OpenWrt Linux'],
            ['subscription_os_version', _('Версия ОС клиента'), _('Версия ядра роутера')],
            ['subscription_device_model', _('Модель устройства клиента'), _('Модель роутера')]
        ].forEach(function(field) {
            var option = st.option(form.Value, field[0], field[1]);
            option.placeholder = field[2];
            option.rmempty = true;
            option.password = field[0] === 'subscription_hwid';
            option.validate = function(sectionid, value) {
                return !/[\r\n\x00]/.test(String(value || '')) || _('Значение должно занимать одну строку');
            };
            if (field[0] === 'subscription_user_agent')
                option.description = _('Для всех ссылок подписок. Свой User-Agent отключает автоматический подбор.');
            if (field[0] === 'subscription_hwid')
                option.description = _('Если подписка привязана к приложению, укажите его ID и параметры клиента. Пустые поля заполняются данными роутера.');
        });

		if (L.toArray(uci.get('hybrid-failover','settings','subscription_urls')).some(function(v) { return /^vpn:\/\//i.test(v); })) {
			o = st.option(form.Flag, 'amnezia_failover', _('Менять страну Amnezia при обрыве'));
			o.default = '1';
			o.rmempty = false;
			o.description = _('После трёх ошибок подряд роутер ещё раз проверит туннель. Если связи нет, он запросит другую страну с тем же протоколом. Не чаще раза в 10 минут.');
		}
		o = st.option(form.ListValue, 'subscription_update_interval', _('Обновлять подписки'));
		o.value('off', _('вручную'));
		o.value('1h', _('раз в час'));
		o.value('3h', _('каждые 3 часа'));
		o.value('6h', _('каждые 6 часов'));
		o.value('12h', _('каждые 12 часов'));
		o.value('1d', _('раз в сутки'));
		o.default = 'off';
		o.description = _('Заменяются только каналы из подписки. Добавленные вручную остаются.');

		var info = E('div',{},subscriptionStatusNode(hfui.unwrapData(loaded[1])));
		var button = E('button',{'class':'btn cbi-button cbi-button-action',type:'button',
			click:ui.createHandlerFn(this,function() {
				return refresh().then(function(res) {
					hfui.notifyRpcResult(_('Обновление подписок'),res);
					return hfui.rpc.subscriptionStatus();
				}).then(function(res) {info.replaceChildren(subscriptionStatusNode(hfui.unwrapData(res)));});
			})},_('Обновить подписки'));
		return m.render().then(function(map) {
			var actions = [button, E('button', {type:'button', 'class':'btn cbi-button cbi-button-action',
				click:function() { hfsetup.addPremium(); }}, _('Добавить Amnezia Premium'))];
			L.toArray(uci.get('hybrid-failover','settings','subscription_urls')).forEach(function(raw, index) {
				if (/^vpn:\/\/.*#hf=[a-z]{2},(awg|vless)$/.test(raw))
					actions.push(E('button', {type:'button', 'class':'btn cbi-button', click:function() { hfsetup.manageSlots(index); }},
						'Amnezia #' + (index + 1) + ' · ' + _('Количество подключений')));
			});
			var root = E('div',{'class':'hf-page'},[hfui.pageHeader({title:_('Подписки'),actions:actions}),info,map]);
			hfui.guardForm(m,map,function(dirty) {
				actions.forEach(function(b) { b.disabled = dirty; });
				button.title = dirty ? _('Сначала сохраните изменения') : '';
			});
			hfui.injectStyles(root);
			return root;
		});
	}
});
