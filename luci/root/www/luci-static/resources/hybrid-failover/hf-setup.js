'use strict';
'require baseclass';
'require rpc';
'require ui';
'require uci';
'require hybrid-failover.hf-ui as hfui';

var info = rpc.declare({ object:'hybrid-failover', method:'setup_info' });
var submit = rpc.declare({ object:'hybrid-failover', method:'setup', params:['payload'] });

var services = {
	youtube:['YouTube','www.youtube.com','▶','#cc2020'],
	telegram:['Telegram','telegram.org','➤','#1376a8'],
	discord:['Discord','discord.com','D','#5865dc'],
	netflix:['Netflix','www.netflix.com','N','#b40016'],
	tiktok:['TikTok','www.tiktok.com','♪','#252529'],
	chatgpt:['ChatGPT','chatgpt.com','G','#127959'],
	claude:['Claude','claude.ai','✳','#b24b26'],
	instagram:['Instagram','www.instagram.com','◎','#b32d73']
};

var errors = {
	nothing:_('Выберите сервис или добавьте свой сайт.'),
	device:_('Выберите устройство или введите его IPv4-адрес.'),
	link:_('Вставьте ссылку на подписку или один сервер целиком.'),
	interface:_('Туннель выключен. Включите его в настройках сети.'),
	denied:_('Провайдер отказал в доступе. Проверьте срок подписки и ссылку.'),
	empty:_('В подписке нет поддерживаемых серверов.'),
	fetch:_('Не удалось загрузить подписку. Проверьте ссылку и интернет.'),
	limit:_('В подписке больше 256 серверов. Добавьте её вручную в настройках.'),
	awg:_('Для этого туннеля установите утилиту awg.'),
	offline:_('Через эти серверы не удалось открыть тестовую страницу. Проверьте подключение или попробуйте другую ссылку.'),
	storage:_('Не удалось сохранить настройки. Проверьте свободное место.'),
	expired:_('Проверка устарела. Проверьте подключение ещё раз.'),
	busy:_('Уже идёт настройка. Подождите и повторите попытку.'),
	packages:_('Проверьте установку Hybrid Failover и модулей nft_tproxy и nft_socket.'),
	changed:_('Настройки изменились. Закройте мастер и начните заново.'),
	pending:_('Сначала примените или отмените несохранённые изменения в LuCI.'),
	selection:_('Проверьте названия сайтов и IPv4-адреса устройств.'),
	rolled_back:_('После запуска проверка не прошла. Вернул прежние настройки.'),
	restore:_('Не удалось подтвердить восстановление. Проверьте состояние сервиса в диагностике.')
};

function data(res) {
	var d = hfui.unwrapData(res);
	if (!d || !res.ok || d.error) throw Error(d && d.error || 'config');
	return d;
}

async function run(request) {
	if (request.action !== 'preview') {
		var changes = await uci.changes();
		if (['hybrid-failover','network','dhcp'].some(function(k) { return changes[k] && changes[k].length; }))
			throw Error('pending');
	}
	var result = data(await submit(JSON.stringify(request)));
	for (var i = 0; result.busy && i < 210; i++) {
		await new Promise(function(resolve) { window.setTimeout(resolve, 1000); });
		result = data(await submit(JSON.stringify({ action:'status', job:result.job })));
	}
	if (result.busy) throw Error('config');
	return result;
}

function words(s) {
	return Array.from(new Set(s.trim().split(/[\s,;]+/).filter(Boolean)));
}

function hosts(s) {
	return words(s).map(function(value) {
		var host;
		try {
			if (/^[a-z]+:\/\//i.test(value) && !/^https?:\/\//i.test(value)) throw Error();
			var url = new URL(/^https?:\/\//i.test(value) ? value : 'https://' + value);
			host = url.hostname.replace(/\.$/, '');
			if (url.username || url.password || !host.includes('.') || /^[\d.]+$/.test(host) ||
				host.split('.').some(function(x) { return !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i.test(x); })) throw Error();
		} catch (e) { throw Error('selection'); }
		return host;
	});
}

function button(title, action, primary) {
	return E('button', { type:'button', 'class':'btn cbi-button' + (primary ? ' cbi-button-apply' : ''), click:action }, title);
}

function wizard(config) {
	var step = 0, busy = false, saved = false, preview, selected = [], domains = [], devices = [];
	var leases = [], limit = false, useInterface = false, allowDirect = false, confirmed = false;
	var root = E('div', { 'class':'hf-setup' });
	var message = E('div', { role:'status', 'aria-live':'polite', tabindex:'-1' });
	var link = E('input', { type:'password', autocomplete:'off', autocapitalize:'none', spellcheck:'false',
		maxlength:16384, placeholder:'https://…', 'aria-label':_('Ссылка на подписку или сервер') });
	var iface = E('select', { 'aria-label':_('Туннель') }, (config.interfaces || []).map(function(v) { return E('option', {value:v}, v); }));
	var sites = E('textarea', { rows:2, placeholder:'example.org, example.net', 'aria-label':_('Свои домены') });
	var ips = E('input', { type:'text', placeholder:'192.168.1.15', 'aria-label':_('IPv4-адреса устройств') });
	var picked = new Set();
	var labels = [_('Подключение'), _('Сайты и устройства'), _('Проверка настроек')];
	var style = E('style', {}, [
		'.hf-setup{width:min(36rem,78vw);max-width:100%;overflow-wrap:anywhere;line-height:1.45}',
		'.hf-setup>*+*{margin-top:.9rem}.hf-setup h3{font-size:1.16rem;font-weight:600}',
		'.hf-setup input:not([type=checkbox]),.hf-setup textarea,.hf-setup select{box-sizing:border-box;width:100%;max-width:100%;min-height:2.5rem}',
		'.hf-setup .steps,.hf-setup .grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:.5rem}',
		'.hf-setup .steps span{padding-top:.5rem;border-top:3px solid currentColor;opacity:.6;font-size:.88em}',
		'.hf-setup .steps [aria-current=step]{opacity:1;font-weight:700;border-color:#168675}',
		'.hf-setup .grid{grid-template-columns:repeat(auto-fit,minmax(min(8rem,100%),1fr))}',
		'.hf-setup .row,.hf-setup .foot,.hf-setup label{display:flex;gap:.55rem;align-items:center;flex-wrap:wrap}',
		'.hf-setup .foot{justify-content:flex-end;padding-top:.8rem;border-top:1px solid #8885}',
		'.hf-setup .btn{white-space:normal;height:auto;min-height:2.25rem;margin:0}',
		'.hf-setup .grid button{display:flex;gap:.5rem;align-items:center;background:transparent;color:inherit;border:1px solid #8888;border-radius:.55rem;padding:.6rem;cursor:pointer}',
		'.hf-setup button[aria-pressed=true]{box-shadow:inset 0 0 0 2px #168675;background-color:#1686751c;font-weight:600}',
		'.hf-setup b{background:var(--brand);border-radius:.45rem;color:white;display:grid;place-items:center;width:1.7rem;height:1.7rem}',
		'.hf-setup label{flex-wrap:nowrap;justify-content:flex-start;cursor:pointer;text-align:left;margin:.5rem 0}',
		'.hf-setup label input[type=checkbox]{flex:none;margin:0}.hf-setup small{display:block;opacity:.85}',
		'.hf-setup [role=status]:not(:empty),.hf-setup .note{padding:.7rem;border-inline-start:3px solid #168675;background:#16867510}',
		'.hf-setup [role=status].error,.hf-setup .warn{border-color:#dc882b;background:#dc882b14}',
		'.hf-setup [role=status]:empty{display:none}.hf-setup .leases{max-height:10rem;overflow:auto}'
	].join('\n'));

	function close() {
		if (busy) return;
		link.value = '';
		if (preview && !saved) submit(JSON.stringify({action:'discard',preview:preview.preview})).catch(function() {});
		ui.hideModal();
		if (saved) window.location.reload();
	}
	function go(n) {
		step = n;
		message.textContent = '';
		render();
	}
	function check(title, checked, change) {
		var input = E('input', { type:'checkbox', change:function() { change(input.checked); } });
		input.checked = checked;
		return E('label', {}, [input, E('span', {}, title)]);
	}
	function fail(e) {
		message.className = 'error';
		message.textContent = errors[e.message] || _('Нет ответа от роутера. Обновите страницу и проверьте состояние сервиса.');
		message.focus();
	}
	async function execute(req, text, done) {
		if (busy) return;
		busy = true;
		message.className = '';
		message.textContent = text;
		render();
		try {
			var d = await run(req);
			if ((req.action === 'apply' && !d.applied) || (req.action === 'undo' && !d.restored) ||
				(req.action === 'preview' && !d.preview)) throw Error('config');
			busy = false;
			if (req.action !== 'preview') saved = true;
			if (root.isConnected) done(d);
		} catch (e) {
			busy = false;
			if (e.message === 'expired') step = 0;
			render();
			fail(e);
		}
	}
	function undo() {
		if (!window.confirm(_('Вернуть настройки Hybrid Failover, которые были до запуска мастера?'))) return;
		execute({action:'undo'}, _('Возвращаю прежние настройки…'), function() { go(4); });
	}
	function test() {
		var req = useInterface ? {interface:iface.value} : {link:link.value.trim()};
		if (!req.interface && !req.link) return fail(Error('link'));
		req.action = 'preview';
		execute(req, _('Проверяю подключение через серверы…'), function(d) {
			preview = d;
			confirmed = false;
			go(1);
		});
	}
	function review() {
		try {
			domains = Array.from(new Set(hosts(sites.value)));
			devices = limit ? Array.from(new Set(Array.from(picked).concat(words(ips.value)))) : [];
			if (!selected.length && !domains.length) throw Error('nothing');
			if (limit && !devices.length) throw Error('device');
			if (domains.length > 64 || devices.length > 128 || devices.some(function(ip) {
				return !/^(\d{1,3}\.){3}\d{1,3}$/.test(ip) || ip.split('.').some(function(n) { return Number(n)>255 || String(Number(n))!==n; });
			})) throw Error('selection');
			go(2);
		} catch (e) { fail(e); }
	}
	function apply() {
		if (!preview.factory && !confirmed) return;
		execute({action:'apply', preview:preview.preview, services:selected, devices:devices, domains:domains,
			direct:allowDirect, replace:confirmed}, _('Сохраняю копию, запускаю сервис и проверяю подключение…'), function() {
			link.value = '';
			go(3);
		});
	}
	function render() {
		var body = [style], actions = [];
		function add(node) { body.push(node); }
		function note(text, warn) { add(E('div', {'class':warn ? 'note warn' : 'note'}, text)); }
		if (step < 3) add(E('div', {'class':'steps'}, labels.map(function(title, i) {
			return E('span', {'aria-current':i === step ? 'step' : 'false'}, (i+1) + '. ' + title);
		})));
		if (busy) {
			root.replaceChildren(style, message);
			return;
		}
		actions.push(button(step < 3 ? _('Отмена') : _('Закрыть'), close));
		if (step === 0) {
			add(E('h3', {}, _('Как подключиться?')));
			if (iface.options.length) add(check(_('Использовать готовый туннель на роутере'), useInterface, function(v) { useInterface = v; render(); }));
			if (!useInterface) add(E('div', {}, link.getAttribute('aria-label')));
			add(useInterface ? iface : link);
			add(E('small', {}, _('Проверю, открывается ли тестовая страница через туннель. Пока ничего не поменяется.')));
			if (!config.factory) note(_('У вас уже настроен Hybrid Failover. На последнем шаге можно заменить настройки целиком.'), true);
			if (config.restore) actions.push(button(_('Вернуть прежние настройки'), undo));
			actions.push(button(_('Проверить'), test, true));
		} else if (step === 1) {
			note(_('Ответили серверы: %d из %d').format(preview.available, preview.total)
				+ (preview.available > 1 ? ' · ' + _('Есть резерв') : '')
				+ (preview.deferred ? ' · ' + _('AWG проверю при запуске') : ''));
			add(E('h3', {}, _('Что открывать через туннель?')));
			var tiles = {};
			function mark(keys) {
				var remove = keys.every(function(k) { return selected.includes(k); });
				selected = remove ? selected.filter(function(k) { return !keys.includes(k); }) : Array.from(new Set(selected.concat(keys)));
				Object.keys(tiles).forEach(function(k) { tiles[k].setAttribute('aria-pressed', selected.includes(k)); });
			}
			add(E('div', {'class':'row'}, [
				[_('Видео'),['youtube','netflix','tiktok']],
				[_('Соцсети'),['telegram','discord','instagram']],
				[_('Нейросети'),['chatgpt','claude']],
				[_('Все сервисы'),Object.keys(services)]
			].map(function(group) { return button(group[0], function() { mark(group[1]); }); })));
			add(E('div', {'class':'grid'}, Object.keys(services).map(function(k) {
				var item = services[k];
				return tiles[k] = E('button', {type:'button', 'aria-pressed':String(selected.includes(k)), click:function() { mark([k]); }}, [
					E('b', {'aria-hidden':'true', style:'--brand:'+item[3]}, item[2]), E('span', {}, item[0])
				]);
			})));
			add(E('div', {}, sites.getAttribute('aria-label')));
			add(sites);
			add(check(_('Только для выбранных устройств'), limit, function(v) { limit = v; render(); }));
			if (limit) {
				add(E('div', {'class':'leases'}, leases.map(function(l) {
					var ip = l.ipaddr || l.ip || l.address;
					return check([l.hostname, ip].filter(Boolean).join(' · '), picked.has(ip), function(v) { if (v) picked.add(ip); else picked.delete(ip); });
				})));
				add(ips);
				add(E('small', {}, _('Можно вписать IPv4 через запятую. Закрепите адреса за устройствами в DHCP.')));
			}
			actions.push(button(_('Назад'), function() { go(0); }), button(_('Далее'), review, true));
		} else if (step === 2) {
			add(E('h3', {}, _('Через туннель')));
			add(E('div', {}, selected.map(function(k) { return services[k][0]; }).concat(domains).join(', ')));
			add(E('div', {}, devices.length ? devices.join(', ') : _('Все устройства домашней сети')));
			note(_('Остальные сайты будут открываться как обычно. Мастер включит сервис, настроит DNS и отключит IPv6 в локальной сети.'));
			if (preview.subscription) add(E('div', {}, _('Подписка будет обновляться раз в сутки.')));
			add(check(_('Разрешить прямой выход, если все туннели недоступны'), allowDirect, function(v) { allowDirect = v; render(); }));
			if (!allowDirect) add(E('small', {}, _('Пока сервис включён, выбранные сайты без туннеля не откроются.')));
			add(E('small', {}, _('Перед запуском сохраню копию настроек. Если проверка не пройдёт, верну их обратно.')));
			var start = button(_('Сохранить и применить'), apply, true);
			if (!preview.factory) {
				start.disabled = !confirmed;
				add(check(_('Заменить все настройки Hybrid Failover, включая подписки, каналы и правила'), confirmed, function(v) { start.disabled = !(confirmed = v); }));
			}
			actions.push(button(_('Назад'), function() { go(1); }), start);
		} else if (step === 3) {
			note(_('Готово. Сервис запущен, DNS и подключение через туннель проверены.'));
			add(hfui.routeLookup(selected.length ? services[selected[0]][1] : domains[0], devices[0]));
			actions.unshift(button(_('Вернуть прежние настройки'), undo));
		} else note(_('Прежние настройки восстановлены.'));
		add(message);
		add(E('div', {'class':'foot'}, actions));
		root.replaceChildren.apply(root, body);
	}
	link.addEventListener('keydown', function(e) { if (e.key === 'Enter') { e.preventDefault(); test(); } });
	render();
	ui.showModal(_('Быстрая настройка'), [root]);
	hfui.preference('setupSkipped', '1');
	hfui.rpc.dhcpLeases().then(function(res) {
		var d = hfui.unwrapData(res) || {};
		leases = (d.leases || d.dhcp_leases || (d.dhcp && d.dhcp.leases) || d['dhcp.leases'] || []).filter(function(l) {
			return /^\d+\.\d+\.\d+\.\d+$/.test(l.ipaddr || l.ip || l.address);
		});
		if (step === 1 && limit && root.isConnected && !busy) render();
	}).catch(function() {});
}

function openSetup(auto) {
	if (auto && hfui.preference('setupSkipped')) return;
	return info().then(function(res) {
		var d = data(res);
		if (!auto || (d.factory && !hfui.preference('setupSkipped') && !document.body.classList.contains('modal-overlay-active'))) wizard(d);
	}).catch(function() {
		if (!auto) ui.addNotification(null, E('p', {}, _('Не удалось открыть мастер. Проверьте версии LuCI и Hybrid Failover.')));
	});
}

return baseclass.extend({
	auto:function() { return openSetup(true); },
	button:function() { return button(_('Быстрая настройка'), function() { return openSetup(false); }); }
});
