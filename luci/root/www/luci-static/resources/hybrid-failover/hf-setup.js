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
	selection:_('Проверьте названия сайтов и IPv4-адреса устройств.'),
	input:_('Роутер не принял запрос. Обновите страницу и откройте мастер заново.'),
	config:_('Не удалось прочитать настройки. Проверьте файл /etc/config/hybrid-failover.'),
	worker:_('Роутер не смог запустить мастер. Проверьте свободную память и установку Hybrid Failover.'),
	timeout:_('Роутер не успел ответить. Проверьте состояние сервиса в обзоре перед повторной попыткой.'),
	expired:_('Проверка устарела. Проверьте подключение ещё раз.'),
	busy:_('Уже идёт настройка. Подождите и повторите попытку.'),
	changed:_('Настройки изменились. Закройте мастер и начните заново.'),
	pending:_('Сначала примените или отмените несохранённые изменения в LuCI.'),
	storage:_('Не удалось сохранить настройки. Проверьте свободное место.'),
	packages:_('Не удалось проверить компоненты роутера. Обновите Hybrid Failover и приложение LuCI до одной версии.'),
	missing_uci:_('На роутере нет команды uci. Установите пакет uci.'),
	missing_ip:_('Команда ip недоступна. Установите ip-tiny или ip-full.'),
	missing_crontab:_('Команда crontab недоступна. Проверьте, что в BusyBox включён crontab.'),
	missing_init:_('Не запускается /etc/init.d/hybrid-failover. Проверьте права на запуск или переустановите Hybrid Failover.'),
	missing_dnsmasq:_('Не запускается /etc/init.d/dnsmasq. Проверьте установку dnsmasq и права на запуск.'),
	missing_nft:_('Команда nft недоступна. Установите nftables-json для вашей версии OpenWrt.'),
	nft_tables:_('Не удалось прочитать таблицы nftables. Выполните nft list tables по SSH и проверьте ошибку в системном журнале.'),
	nft_tproxy:_('Не работает перехват трафика (nft_tproxy). Установите kmod-nft-tproxy для текущего ядра.'),
	denied:_('Провайдер отказал в доступе. Проверьте срок подписки и ссылку.'),
	not_found:_('Подписка по этой ссылке не найдена. Скопируйте новую ссылку у провайдера.'),
	rate_limit:_('Слишком много запросов к подписке. Подождите несколько минут и повторите проверку.'),
	provider:_('Ошибка на сервере подписки. Попробуйте позже или обратитесь к провайдеру.'),
	too_large:_('Подписка больше 4 МБ. Запросите у провайдера список поменьше.'),
	fetch_timeout:_('Сервер подписки не ответил вовремя. Проверьте доступ к нему с роутера и повторите попытку.'),
	fetch:_('Не удалось загрузить подписку. Проверьте ссылку и интернет.'),
	empty:_('Сервер не вернул ни одного поддерживаемого подключения. Скопируйте ссылку на подписку из раздела импорта у провайдера.'),
	limit:_('В подписке больше 256 серверов. Добавьте её вручную в настройках.'),
	amnezia:_('Не удалось прочитать ключ Amnezia. Заново скопируйте всю ссылку из приложения, включая начало и конец.'),
	premium_target:_('В основной секции включите резервные каналы VPN или выберите несколько прокси-серверов.'),
	amnezia_duplicate:_('Профиль Amnezia дублируется. Проверьте список подписок.'),
	amnezia_api:_('Ключ API Amnezia не подходит. Скопируйте ключ Amnezia Premium целиком или экспортируйте профиль AmneziaWG или Xray.'),
	amnezia_network:_('Шлюз Amnezia не ответил. Проверьте интернет и DNS на роутере и повторите попытку.'),
	amnezia_denied:_('Amnezia отклонила ключ. Скопируйте действующий ключ из приложения.'),
	amnezia_confirm:_('Откройте приложение Amnezia, подтвердите доступ и повторите попытку.'),
	amnezia_slow:_('Недостаточно ответивших серверов. Уменьшите число подключений или выберите страны вручную.'),
	amnezia_cleanup:_('Не удалось освободить тестовое место. Проверьте устройства в приложении Amnezia.'),
	amnezia_limit:_('Свободных мест нет. Удалите ненужное устройство в приложении Amnezia и повторите проверку.'),
	amnezia_expired:_('Подписка Amnezia истекла. Продлите её и повторите проверку.'),
	amnezia_rate:_('Слишком много запросов к Amnezia. Подождите несколько минут.'),
	amnezia_country:_('Для этой страны нет выбранного протокола. Выберите другую страну или протокол.'),
	amnezia_response:_('Amnezia не вернула подходящий профиль. Выберите другую страну или протокол и попробуйте снова.'),
	amnezia_version:_('Amnezia требует новую версию клиента. Проверьте обновления Hybrid Failover.'),
	unsupported_export:_('В ключе Amnezia нет поддерживаемого профиля. Экспортируйте профиль AmneziaWG или Xray с настройками сервера.'),
	awg:_('Не найдена команда awg. Установите amneziawg-tools и проверьте, что kmod-amneziawg подходит для вашего ядра.'),
	awg_interface:_('Не удалось создать интерфейс AmneziaWG. Проверьте, что установлен kmod-amneziawg для текущего ядра и доступна команда ip link.'),
	awg_version:_('Для параметров этого профиля нужны amneziawg-tools и kmod-amneziawg версии 3.1 или новее. Обновите оба пакета.'),
	awg_config:_('Команда awg не приняла настройки туннеля. Экспортируйте профиль заново и проверьте версию amneziawg-tools.'),
	awg_address:_('Не удалось назначить адрес интерфейсу AmneziaWG. Проверьте IP-адрес и маску в профиле.'),
	proxy_config:_('Не удалось создать подключение. Проверьте протокол и параметры сервера или получите новую ссылку.'),
	lookup:_('Роутер не смог определить IP-адрес по имени. Проверьте адрес сервера и настройки DNS на роутере.'),
	refused:_('Сервер отклонил соединение. Проверьте адрес и порт или выберите другой сервер.'),
	certificate:_('Роутер не смог проверить сертификат подписки. Проверьте дату на роутере и сертификат сайта.'),
	probe_timeout:_('Время проверки подключения истекло. Проверьте доступ к серверу с роутера или попробуйте другой сервер.'),
	probe_tls:_('Не удалось установить защищённое соединение с тестовым сайтом. Проверьте время на роутере и попробуйте другой сервер.'),
	probe_http:_('Тестовый сайт вернул ошибку или перенаправление. Проверьте доступ к www.gstatic.com через туннель.'),
	offline:_('Через эти серверы не удалось открыть тестовую страницу. Проверьте подключение или попробуйте другую ссылку.'),
	enable:_('Не удалось включить автозапуск. Проверьте свободное место и права на /etc/rc.d.'),
	restart:_('Сервис не перезапустился. Проверьте записи Hybrid Failover в системном журнале.'),
	engine:_('Движок не запустился за 28 секунд. Проверьте свободную память и журнал Hybrid Failover.'),
	rules:_('Проверка правил перехвата не прошла. Проверьте правила nftables и маршруты в диагностике.'),
	dns:_('dnsmasq не передаёт запросы из локальной сети движку. Проверьте настройки пересылки DNS и другие DNS-сервисы.'),
	fakeip:_('Проверка Fake IP не прошла. В обзоре откройте Инструменты и нажмите «Проверить DNS движка».'),
	cron:_('В crontab нет подтверждённого задания для обновления подписки. Проверьте crontab -l и работу cron.'),
	subscription_status:_('Не удалось записать состояние подписки. Проверьте свободное место и права на запись.'),
	rolled_back:_('После запуска проверка не прошла. Вернул прежние настройки.'),
	restore:_('Не удалось подтвердить восстановление. Проверьте состояние сервиса в диагностике.')
};

function data(res) {
	var d = hfui.unwrapData(res);
	if (!d || !res.ok || d.error) {
		var err = Error(d && d.error || 'rpc');
		err.issues = d && Array.isArray(d.issues) ? d.issues : [];
		throw err;
	}
	return d;
}

async function run(request) {
	if (request.action !== 'preview') {
		var changes = await uci.changes();
		if (['hybrid-failover','network','dhcp'].some(function(k) { return changes[k] && changes[k].length; }))
			throw Error('pending');
	}
	var result = data(await submit(JSON.stringify(request)));
	for (var i = 0; result.busy && i < 360; i++) {
		await new Promise(function(resolve) { window.setTimeout(resolve, 1000); });
		result = data(await submit(JSON.stringify({ action:'status', job:result.job })));
	}
	if (result.busy) throw Error('timeout');
	return result;
}

function errorText(code) {
	return typeof code === 'string' && Object.prototype.hasOwnProperty.call(errors, code) ? errors[code] : '';
}

function showFailure(message, e) {
	var details = (e.issues || []).map(errorText).filter(Boolean);
	var title = errorText(e.message) || _('Нет ответа от роутера. Обновите страницу и проверьте состояние сервиса.');
	if (e.message === 'packages' && details.length)
		title = _('Проверка роутера не пройдена');
	message.className = 'error';
	message.textContent = '';
	message.appendChild(E(details.length ? 'strong' : 'span', {}, title));
	details.forEach(function(text) { message.appendChild(E('div', {}, text)); });
	if (e.message === 'packages' && details.length)
		message.appendChild(E('small', {}, _('После исправления повторите проверку.')));
	message.focus();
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

function slotPicker(info, existing, protocol, first) {
	var slots = info.router_slots || (info.registered ? [1] : []);
	var free = Math.max(0, info.max_device_count - info.active_device_count);
	var count = E('select', {'aria-label':_('Количество подключений')});
	var extra = E('div', {'class':'grid'});
	var warning = E('small', {role:'status'});
	var fields = [];
	var start = existing.length || 1;
	for (var i = 1; i <= 7; i++) {
		var option = E('option', {value:String(i)}, String(i));
		option.disabled = i > existing.length && (info.max_device_count ?
			i - slots.filter(function(s) { return s <= i; }).length > free : i > 1);
		count.appendChild(option);
	}
	count.value = String(start);
	function update() {
		var n = Number(count.value), previous = fields.map(function(f) { return f.value; });
		fields = [];
		extra.replaceChildren();
		for (var i = start; i < n; i++) {
			var field = E('select', {'aria-label':_('Страна сервера') + ' ' + (i + 1)}, [
				E('option', {value:''}, (i + 1) + ' · ' + _('Автоматически'))
			]);
			info.available_countries.forEach(function(c) {
				if (!c.available_protocols.includes(protocol()) || existing.includes(c.server_country_code) ||
					c.server_country_code === first()) return;
				field.appendChild(E('option', {value:c.server_country_code}, c.server_country_name || c.server_country_code.toUpperCase()));
			});
			if (previous[i-start]) field.value = previous[i-start];
			if (field.selectedIndex < 0) field.selectedIndex = 0;
			fields.push(field);
			extra.appendChild(field);
		}
		warning.textContent = n < existing.length ? _('После применения последние каналы будут удалены, их места в подписке освободятся.') :
			_('Новых мест потребуется %d').format(n - slots.filter(function(s) { return s <= n; }).length);
	}
	count.addEventListener('change', update);
	update();
	return {node:E('div', {}, [
		E('p', {}, _('На роутере %d, свободно %d').format(slots.length, free)),
		E('label', {}, [_('Количество подключений'), count]), extra, warning, E('p', {}, _('Автовыбор сравнит несколько стран через туннель. Это может занять несколько минут.'))
	]), update:update, count:count, values:function() { return fields.map(function(f) { return f.value; }); }};
}

async function manageSlots(index) {
	try {
		var d = await run({action:'slots', source:index});
		var picker = slotPicker(d.account, d.countries, function() { return d.protocol; }, function() { return ''; });
		var msg = E('p', {role:'status'});
		var save = button(_('Применить'), async function() {
			var n = Number(picker.count.value);
			if (save.disabled || n === d.countries.length) return;
			save.disabled = true;
			msg.textContent = _('Обновляю подключения…');
			try {
				var result = await run({action:'resize', source:index, revision:d.revision, amneziaCount:n, amneziaExtra:picker.values()});
				if (!result.resized) throw Error('rpc');
				if (result.releaseFailed) window.alert(_('Каналы удалены. Проверьте свободные места в приложении Amnezia.'));
				window.location.reload();
			} catch (e) {
				msg.textContent = errorText(e.message) || e.message;
				save.disabled = false;
			}
		}, true);
		ui.showModal('Amnezia Premium', [E('p', {}, d.countries.join(', ').toUpperCase() + ' · ' + d.protocol.toUpperCase()),
			picker.node, msg, E('div', {'class':'right'}, [button(_('Закрыть'), ui.hideModal), save])]);
	} catch (e) { ui.addNotification(null, E('p', {}, errorText(e.message) || e.message)); }
}

function wizard(config) {
	var step = 0, busy = false, saved = false, preview, selected = [], domains = [], devices = [];
	var leases = [], limit = false, useInterface = false, allowDirect = false, confirmed = false;
	var root = E('div', { 'class':'hf-setup' });
	var message = E('div', { role:'status', 'aria-live':'polite', tabindex:'-1' });
	var link = E('input', { type:'password', autocomplete:'off', autocapitalize:'none', spellcheck:'false',
		maxlength:16384, placeholder:'https://…', 'aria-label':_('Ссылка на подписку или сервер') });
	var account, country, protocol, picker, revision;
	if (config.append) {
		link.placeholder = 'vpn://…';
		link.setAttribute('aria-label', _('Ключ Amnezia Premium'));
	}
	function showCountries(info) {
		account = info;
		country = E('select', {'aria-label':_('Страна сервера')}, [E('option', {value:''}, _('Автоматически по задержке'))].concat(info.available_countries.map(function(c) {
			var label = c.server_country_name || c.server_country_code.toUpperCase();
			try { label = new Intl.DisplayNames([document.documentElement.lang || navigator.language], {type:'region'}).of(c.server_country_code.toUpperCase()); } catch (_) {}
			return E('option', {value:c.server_country_code}, label);
		})));
		protocol = E('select', {'aria-label':_('Протокол подключения')});
		function updateProtocols() {
			var choice = protocol.value || info.protocol;
			var list = country.value ? info.available_countries[country.selectedIndex - 1].available_protocols :
				Array.from(new Set(info.available_countries.flatMap(function(c) { return c.available_protocols; })));
			protocol.replaceChildren();
			list.forEach(function(p) { protocol.appendChild(E('option', {value:p}, p === 'awg' ? 'AmneziaWG' : 'VLESS')); });
			if (list.includes(choice)) protocol.value = choice;
		}
		country.addEventListener('change', updateProtocols);
		updateProtocols();
		picker = slotPicker(info, [], function() { return protocol.value; }, function() { return country.value; });
		country.addEventListener('change', picker.update);
		protocol.addEventListener('change', picker.update);
		go(0);
	}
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
		'.hf-setup [role=status].error>*+*{margin-top:.55rem}',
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
		showFailure(message, e);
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
				(req.action === 'preview' && !d.preview && !d.amnezia)) throw Error('rpc');
			busy = false;
			if (req.action !== 'preview' && req.action !== 'premium') saved = true;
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
		if (!useInterface && account) {
			if (!account.registered && account.max_device_count > 0 && account.active_device_count >= account.max_device_count) {
				account = null;
				render();
				return fail(Error('amnezia_limit'));
			}
			req.amneziaCount = Number(picker.count.value);
			req.amneziaExtra = picker.values();
			req.amneziaCountry = country.value;
			req.amneziaProtocol = protocol.value;
		}
		if (config.append) {
			if (!req.link.startsWith('vpn://')) return fail(Error('amnezia_api'));
			req.action = account ? 'append' : 'premium';
			req.revision = revision;
			return execute(req, _('Проверяю подключение через серверы…'), function(d) {
				if (req.action === 'premium' && d.amnezia && d.revision) {
					revision = d.revision;
					return showCountries(d.amnezia);
				}
				if (!d.resized) throw Error('rpc');
				close();
			});
		}
		req.action = 'preview';
		execute(req, _('Проверяю подключение через серверы…'), function(d) {
			if (d.amnezia) return showCountries(d.amnezia);
			if (req.amneziaProtocol) account.registered = true;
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
		if (!config.append && step < 3) add(E('div', {'class':'steps'}, labels.map(function(title, i) {
			return E('span', {'aria-current':i === step ? 'step' : 'false'}, (i+1) + '. ' + title);
		})));
		if (busy) {
			root.replaceChildren(style, message);
			return;
		}
		actions.push(button(step < 3 ? _('Отмена') : _('Закрыть'), close));
		if (step === 0) {
			if (config.append) note(_('Каналы добавятся в основную секцию. Остальные подписки и правила сохранятся.'));
			else add(E('h3', {}, _('Как подключиться?')));
			if (iface.options.length) add(check(_('Использовать готовый туннель на роутере'), useInterface, function(v) { useInterface = v; render(); }));
			if (!useInterface) add(E('div', {}, link.getAttribute('aria-label')));
			add(useInterface ? iface : link);
			if (!useInterface && account) {
				add(E('strong', {}, 'Amnezia Premium' + (account.max_device_count ? ' · ' + _('Занято мест %d из %d').format(account.active_device_count, account.max_device_count) : '')));
				add(E('div', {'class':'grid'}, [country, protocol]));
				add(picker.node);
				note(account.registered ? _('Этот роутер уже в подписке. Запрос нового профиля может заменить его текущее подключение.') :
					_('Каждый новый канал занимает место в подписке, даже если закрыть мастер. Освободить место можно в приложении Amnezia.'), true);
			} else if (!config.append) add(E('small', {}, _('Проверю, открывается ли тестовая страница через туннель. Пока ничего не поменяется.')));
			if (!config.factory) note(_('У вас уже настроен Hybrid Failover. На последнем шаге можно заменить настройки целиком.'), true);
			if (config.restore) actions.push(button(_('Вернуть прежние настройки'), undo));
			actions.push(button(!useInterface && account ? (config.append ? _('Добавить') : _('Получить профиль и проверить')) : _('Проверить'), test, true));
		} else if (step === 1) {
			if (preview.measured && preview.measured.length)
				note(_('Замеры через туннель') + ' · ' + preview.measured.map(function(m) { return m.country.toUpperCase() + ' ' + _('%d мс').format(m.ms); }).join(', '));
			if (preview.deferred && !preview.available) note(_('Профиль AmneziaWG получен. Проверю соединение при запуске туннеля.'));
			else note(_('Ответили серверы: %d из %d').format(preview.available, preview.total)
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
	link.addEventListener('input', function() {
		if (account) { account = null; render(); link.focus(); }
	});
	link.addEventListener('keydown', function(e) { if (e.key === 'Enter') { e.preventDefault(); if (account) country.focus(); else test(); } });
	render();
	ui.showModal(config.append ? _('Добавить Amnezia Premium') : _('Быстрая настройка'), [root]);
	if (config.append) return;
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
	}).catch(function(e) {
		if (!auto) ui.addNotification(null, E('p', {}, errorText(e.message) || _('Не удалось открыть мастер. Проверьте версии LuCI и Hybrid Failover.')));
	});
}

return baseclass.extend({
	addPremium:function() { wizard({append:true, factory:true}); },
	manageSlots:manageSlots,
	errorText:errorText,
	auto:function() { return openSetup(true); },
	button:function() { return button(_('Быстрая настройка'), function() { return openSetup(false); }); }
});
