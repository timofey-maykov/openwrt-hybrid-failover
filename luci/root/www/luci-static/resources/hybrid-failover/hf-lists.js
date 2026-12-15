'use strict';
'require baseclass';
'require uci';
'require hybrid-failover.hf-ui as hfui';

var PKG = 'hybrid-failover';

function slug(s) {
	var map = { а: 'a', б: 'b', в: 'v', г: 'g', д: 'd', е: 'e', ё: 'e', ж: 'zh', з: 'z', и: 'i', й: 'y', к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ф: 'f', х: 'h', ц: 'c', ч: 'ch', ш: 'sh', щ: 'sch', ы: 'y', э: 'e', ю: 'yu', я: 'ya' };
	s = String(s || '').toLowerCase().replace(/[а-яё]/g, function(c) { return map[c] || ''; });
	return s.replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 24);
}

function routeSectionName(section, key) {
	return ('lr_' + section + '_' + key).replace(/[^a-zA-Z0-9_]/g, '_');
}

function listText(name, key) {
	if (!name) return '';
	return [uci.get(PKG, name, key + '_text')].concat(uci.get(PKG, name, key) || []).filter(Boolean).join('\n');
}

function writeRoutes(section, changes) {
	var reserved = Object.create(null);
	var reuse = Object.create(null);
	uci.sections(PKG, 'list_route', function(s) {
		var name = s['.name'];
		reserved[name] = true;
		if (s.section !== section || !Array.isArray(s.lists) ||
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
			var base = routeSectionName(section, key), i = 2;
			name = base;
			while (reserved[name] || uci.get(PKG, name))
				name = base + '_' + i++;
			reserved[name] = true;
			uci.add(PKG, 'list_route', name);
			uci.set(PKG, name, 'section', section);
		}
		uci.set(PKG, name, 'lists', [key]);
		uci.set(PKG, name, 'channel', change.channel);
		uci.set(PKG, name, 'on_down', change.down);
	});
}

function pinned(id) { return !['auto','balance','direct','block'].includes(id); }

function enabled(s, section) {
	return s.section === section && (!s.enabled || /^(1|yes|true)$/i.test(s.enabled));
}

function readBindings(section) {
	var bindings = Object.create(null);
	uci.sections(PKG, 'list_route', function(s) {
		if (!enabled(s, section) || !Array.isArray(s.lists) || !s.channel || s.channel === 'auto') return;
		// Match listroutes.BoundLists, where the first explicit route wins.
		s.lists.forEach(function(key) {
			key = key.trim();
			if (!bindings[key]) bindings[key] = s;
		});
	});
	return bindings;
}

function editor(section, sec) {
	var drafts = [], bindings = readBindings(section);
	var root = E('div', { 'class': 'hf-named' });
	function changed() { root.dispatchEvent(new Event('change', { bubbles: true })); }
	function choice(value, label) { return E('option', { value: value }, label); }
	function add(name, label) {
		var route = bindings['user:' + name] || {};
		var old = route.channel || 'auto', oldDown = route.on_down || 'pool';
		var initial = listText(name, 'domains');
		var title = E('input', { type: 'text', 'class': 'cbi-input-text', value: label, placeholder: _('Свой список') });
		var domains = E('textarea', { rows: 4, placeholder: 'example.com\ncdn.example.org', spellcheck: 'false' }, initial);
		var options = [choice('auto', _('Пул секции'))];
		var channels = sec.channels || [];
		channels.forEach(function(c) {
			if (!c.excluded || c.id === old) options.push(choice(c.id, hfui.routeLabel(sec, c)));
		});
		options.push(choice('balance', _('Делить по каналам')), choice('direct', _('Напрямую, без туннеля')), choice('block', _('Блокировать')));
		if (pinned(old) && !channels.some(function(c) { return c.id === old; }))
			options.push(choice(old, _('Удаленный канал %s').format(old)));
		var channel = E('select', { 'class': 'cbi-input-select' }, options);
		var down = E('select', { 'class': 'cbi-input-select' }, [
			choice('pool', _('В пул секции')), choice('tunnel', _('Только через туннели')),
			choice('direct', _('Напрямую')), choice('block', _('Не пускать'))
		]);
		channel.value = old;
		down.value = oldDown;
		var fallback = E('label', {}, [_('Если канал упал'), down]);
		function update() { fallback.style.display = pinned(channel.value) ? '' : 'none'; }
		update();
		channel.addEventListener('change', update);
		var summary = E('summary', {}, label || _('Свой список'));
		title.addEventListener('input', function() { summary.textContent = title.value.trim() || _('Свой список'); });
		var d = { name: name, title: title, domains: domains, channel: channel, down: down,
			label: label, initial: initial, old: old, oldDown: oldDown, mixed: !!listText(name, 'subnets') };
		var card = d.card = E('details', {}, [
			summary, E('label', {}, [_('Название'), title]), E('label', {}, [_('Домены'), domains]),
			d.mixed ? E('small', {}, _('В списке есть и подсети. Их можно изменить в разделе «Сервисы и каналы».')) : '',
			E('label', {}, [_('Канал'), channel]), fallback,
			E('button', { type: 'button', 'class': 'btn cbi-button cbi-button-remove', click: function() {
				if (d.name && !confirm(_('Удалить список «%s» со всеми его адресами и привязкой? Проверьте, какие правила останутся в секции.').format(label))) return;
				d.removed = true;
				card.remove();
				changed();
			} }, _('Удалить список'))
		]);
		drafts.push(d);
		root.insertBefore(card, button);
		if (!name) { card.open = true; title.focus(); changed(); }
	}
	var button = E('button', { type: 'button', 'class': 'btn cbi-button cbi-button-add', click: function() { add('', ''); } }, _('+ Свой список'));
	root.appendChild(button);
	uci.sections(PKG, 'user_list', function(s) {
		if (enabled(s, section) && listText(s['.name'], 'domains')) add(s['.name'], s.title || s['.name']);
	});
	function save() {
		var changes = Object.create(null);
		var bad = drafts.find(function(d) {
			return !d.removed && (!d.title.value.trim() || !d.domains.value.split(/[\s,;]+/).some(function(v) { return v && v[0] !== '#'; }));
		});
		if (bad) {
			bad.card.open = true;
			(bad.title.value.trim() ? bad.domains : bad.title).focus();
			return Promise.reject(new Error(_('Укажите название списка и хотя бы один домен.')));
		}
		drafts.forEach(function(d) {
			if (d.removed) {
				if (d.name) {
					uci.remove(PKG, d.name);
					changes['user:' + d.name] = { channel: 'auto' };
				}
				return;
			}
			var t = d.title.value.trim(), ch = d.channel.value;
			var down = pinned(ch) ? d.down.value || 'pool' : 'pool';
			if (!d.name) {
				var base = 'ul_' + (slug(t) || 'list'), i = 2;
				d.name = base;
				while (uci.get(PKG, d.name) || changes['user:' + d.name]) d.name = base + '_' + i++;
				uci.add(PKG, 'user_list', d.name);
				uci.set(PKG, d.name, 'section', section);
			}
			if (t !== d.label) uci.set(PKG, d.name, 'title', t);
			if (d.domains.value !== d.initial) {
				uci.unset(PKG, d.name, 'domains');
				uci.set(PKG, d.name, 'domains_text', d.domains.value.trim());
			}
			if (ch !== d.old || (pinned(ch) && down !== d.oldDown))
				changes['user:' + d.name] = { channel: ch, down: down };
		});
		writeRoutes(section, changes);
		return Promise.resolve();
	}
	return { node: root, save: save };
}

return baseclass.extend({ slug: slug, listText: listText, writeRoutes: writeRoutes, readBindings: readBindings, editor: editor });
