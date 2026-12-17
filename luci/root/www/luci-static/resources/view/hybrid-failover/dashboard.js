'use strict';
'require view';
'require hybrid-failover.hf-grafana as grafana';
'require hybrid-failover.hf-setup as hfsetup';
'require poll';
'require ui';
'require hybrid-failover.hf-ui as hfui';

function subscriptionWarnings(status, now) {
	var pills = [];
	if (!status || status.stale || !status.configured || !status.refreshed || !Array.isArray(status.sources))
		return pills;
	status.sources.forEach(function(src, i) {
		var expiry = new Date(Number(src.expire) * 1000);
		var remaining = expiry.getTime() - now;
		if (!(src.expire > 0) || !isFinite(remaining) || remaining > 7 * 86400000)
			return;
		var label = hfui.subscriptionLabel(i + 1, src.title);
		var date = expiry.toLocaleDateString();
		var text = remaining <= 0 ? _('%s закончилась %s').format(label, date)
			: _('%s заканчивается %s').format(label, date);
		pills.push(hfui.pill(text, remaining <= 0 ? 'bad' : 'warn', text));
	});
	return pills;
}

// Keep names, units and unknown states in sync with the ucode collector.
function prometheusText(sample) {
	if (!sample || typeof sample.running !== 'boolean')
		throw new Error(_('Нет данных'));
	var lines = [];
	function metric(name, help, type, rows) {
		if (!rows.length) return;
		name = 'hybrid_failover_' + name;
		lines.push('# HELP ' + name + ' ' + help, '# TYPE ' + name + ' ' + type);
		rows.forEach(function(row) { lines.push(name + row); });
	}
	metric('engine_running', 'Engine running marker present.', 'gauge', [sample.running ? ' 1' : ' 0']);
	metric('sample_fresh', 'Channel sample available from the last 15 seconds.', 'gauge', [sample.fresh ? ' 1' : ' 0']);
	if (sample.running && sample.fresh) {
		if (!Number.isFinite(sample.updated) || !sample.channels)
			throw new Error(_('Нет данных'));
		metric('sample_timestamp_seconds', 'Unix time of the latest sample.', 'gauge', [' ' + sample.updated]);
		var channels = Object.keys(sample.channels).sort().map(function(key) {
			var parts = key.split('/'), r = sample.channels[key];
			if (parts.length !== 2 || !r) throw new Error(_('Нет данных'));
			return {
				labels: '{section=' + JSON.stringify(parts[0]) + ',channel=' + JSON.stringify(parts[1]) + '} ',
				name: r.name || parts[1], subscription: r.subscription || '',
				values: Object.assign({}, r, {
					excluded: Number(!!r.excluded),
					up: r.delay ? Number(r.up) : null,
					success: r.checked ? Number(r.delay > 0 && !r.held) : null,
					duration: r.checked && r.delay > 0 && !r.held ? r.delay / 1000 : null,
					paused: Number(!!r.paused),
					new_rate: r.new_rate / 100
				})
			};
		});
		metric('channel_info', 'Channel name and subscription by stable ID.', 'gauge', channels.map(function(c) {
			return c.labels.slice(0,-2) + ',name=' + JSON.stringify(c.name) + ',subscription=' + JSON.stringify(c.subscription) + '} 1';
		}));
		[
			['excluded', 'Excluded from channel selection by the user.', 'excluded'],
			['up', 'Availability after the configured failure threshold.', 'up'],
			['probe_success', 'Raw result of the last completed probe.', 'success'],
			['probe_duration_seconds', 'Latency of the latest successful probe in seconds.', 'duration'],
			['probe_timestamp_seconds', 'Unix time of the last completed probe.', 'checked'],
			['probes_paused', 'Probe loop paused due to low traffic.', 'paused'],
			['receive_bytes_total', 'Total bytes received.', 'rx', 'counter'],
			['transmit_bytes_total', 'Total bytes transmitted.', 'tx', 'counter'],
			['connections_total', 'Total connections opened.', 'conns', 'counter'],
			['active_connections', 'Currently open connections.', 'active'],
			['receive_bytes_per_second', 'Received bytes per second.', 'rx_rate'],
			['transmit_bytes_per_second', 'Transmitted bytes per second.', 'tx_rate'],
			['new_connections_per_second', 'Connections opened per second.', 'new_rate']
		].forEach(function(field) {
			var rows = [];
			channels.forEach(function(c) {
				var value = c.values[field[2]];
				if (Number.isFinite(value)) rows.push(c.labels + value);
			});
			metric('channel_' + field[0], field[1], field[3] || 'gauge', rows);
		});
	}
	return lines.join('\n') + '\n';
}

function showMetrics() {
	var title = _('Метрики Prometheus');
	var info = E('div', { 'class':'hf-metrics-info', role:'status' });
	var status = E('small', { role:'status' });
	var search = E('input', { type:'search', 'class':'cbi-input-text',
		placeholder:_('Поиск по метрике, секции или ID канала'),
		'aria-label':_('Поиск по метрикам') });
	var output = E('textarea', { readonly:'', spellcheck:'false', wrap:'soft', 'aria-label':title });
	var text = '';
	function button(label, click) {
		return E('button', { type:'button', 'class':'btn cbi-button cbi-button-action', click:click }, label);
	}
	function render() {
		var q = search.value.trim().toLowerCase();
		var matches = q ? text.split('\n').filter(function(line) {
			return line && line[0] !== '#' && line.toLowerCase().includes(q);
		}) : [];
		output.value = q ? (matches.length ? matches.join('\n') + '\n' : '') : text;
		output.scrollTop = 0;
		copy.disabled = download.disabled = !output.value;
		status.textContent = !text || !q ? '' : matches.length ? _('Найдено строк: %d').format(matches.length) : _('Ничего не найдено');
	}
	function refresh() {
		if (reload.hasAttribute('aria-busy')) return;
		reload.setAttribute('aria-busy', 'true');
		info.textContent = _('Загружаю метрики…');
		return hfui.rpc.channelMetrics().then(function(sample) {
			text = prometheusText(sample);
			info.textContent = !sample.running ? _('Движок остановлен. Данных по каналам нет.') :
				!sample.fresh ? _('Свежих данных по каналам пока нет. Нажмите «Обновить» через несколько секунд.') :
				_('Все секции · Каналов: %d · Замер в %s').format(Object.keys(sample.channels).length, new Date(sample.updated * 1000).toLocaleTimeString());
		}).catch(function() {
			text = '';
			info.textContent = _('Не удалось получить метрики. Проверьте вход в LuCI и повторите попытку.');
		}).then(function() {
			reload.removeAttribute('aria-busy');
			render();
		});
	}
	var reload = button(_('Обновить'), refresh);
	var copy = button(_('Копировать'), function() {
		function manual() {
			output.focus();
			output.select();
			var ok = false;
			try { ok = document.execCommand('copy'); } catch (e) {}
			status.textContent = ok ? _('Скопировано') : _('Текст выделен. Скопируйте его вручную.');
		}
		if (!navigator.clipboard || !navigator.clipboard.writeText) return manual();
		navigator.clipboard.writeText(output.value).then(function() { status.textContent = _('Скопировано'); }, manual);
	});
	function saveFile(filename, data, type) {
		var a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([data], { type:type + ';charset=utf-8' }));
		a.download = filename;
		a.click();
		setTimeout(function() { URL.revokeObjectURL(a.href); }, 1000);
	}
	var download = button(_('Скачать .prom'), function() {
		saveFile('hybrid-failover.prom', output.value, 'text/plain');
	});
	var dashboard = button(_('Скачать для Grafana (.json)'), function() {
		saveFile('hybrid-failover.json', JSON.stringify(grafana.dashboard(), null, 2), 'application/json');
	});
	search.addEventListener('input', render);
	render();
	hfui.showModal(title, [E('div', { 'class':'hf-metrics' }, [
		info, E('div', { 'class':'hf-metrics-bar' }, [search, reload, copy, download]), output, status,
		E('div', { 'class':'hf-metrics-export' }, [dashboard, E('small',{},_('Импортируйте JSON в Grafana и выберите Prometheus. Файл не содержит ваших данных.'))])
	])], null, { wide:true });
	refresh();
}

function confirmExclusion(view, section, x) {
	var title = x.excluded ? _('Вернуть в выбор') : _('Исключить из выбора');
	var body = [E('strong', {}, x.name), E('p',{},x.excluded
		? _('Роутер снова сможет направлять трафик через этот канал.')
		: _('Проверки и обновления подписки продолжатся. Закреплённые сервисы применят свои правила на случай отказа канала.'))];
	if (x.bound) body.push(E('p', {}, x.lists.join(', ')));
	body.push(E('small', {}, _('Настройка сохранится сразу. При применении соединения могут прерваться.')));
	hfui.showModal(title, body, function() {
		return hfui.rpc.setChannelExcluded(section, x.id, x.excluded ? '0' : '1').then(function(res) {
			var data = hfui.unwrapData(res) || {};
			if (!res || !res.ok || !data.ok) {
				var errors = {
					last_channel: _('Оставьте хотя бы один сервер для выбора.'),
					unknown_channel: _('Список каналов изменился. Обновите страницу.'),
					pending_edits: _('Сначала примените или отмените несохранённые изменения.')
				};
				throw new Error(errors[data.error] || _('Не удалось изменить выбор каналов.'));
			}
			ui.addNotification(null, E('p',{},_('Сохранено. Движок применит изменения через несколько секунд.')),'info');
			return view.refreshAll();
		});
	});
}

function exportHistoryFile() {
	return hfui.rpc.exportHistory().then(function(res) {
		var data = hfui.unwrapData(res);
		if (!res || res.ok === false || (data && data.ok === false))
			throw new Error((data && data.error) || (res && res.output) || _('Ошибка'));
		if (!Array.isArray(data))
			data = [];
		var blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
		var a = document.createElement('a');
		a.href = URL.createObjectURL(blob);
		a.download = 'failover-history.json';
		a.click();
		URL.revokeObjectURL(a.href);
	});
}

function primaryErrorForSection(data, section) {
	if (!data || !data.controller)
		return '';
	for (var i = 0; i < data.controller.length; i++) {
		var c = data.controller[i];
		if (c.section === section && c.last_error)
			return c.last_error;
	}
	return '';
}

return view.extend({
	handleSaveApply: null,
	handleSave: null,
	handleReset: null,

	healthBusy: false,
	_lastStatus: null,
	_lastHistory: null,
	_lastDelayHistory: null,
	_subscriptions: null,
	_subscriptionsAt: 0,
	_loadError: null,
	_channelData: null,
	_channelsProbed: false,
	_pollCountdown: 5,
	_lastRefreshTime: '',
	_sectionFilter: '',
	_requestId: 0,
	_switchTarget: '',
	_historyLimit: 15,
	_activeTab: 'overview',
	_monRoot: null,
	_switchSectionEl: null,
	_switchOutboundEl: null,

	saveLocation: function() {
		var params = new URLSearchParams({ tab:this._activeTab, section:this._sectionFilter });
		hfui.preference('monitor',params.toString());
		window.history.replaceState(null,'','#' + params);
	},

	load: function() {
		if (!this._restored) {
			this._restored = true;
			var params = new URLSearchParams(location.hash.slice(1) || hfui.preference('monitor'));
			if (['overview','channels','events','tools'].includes(params.get('tab'))) this._activeTab = params.get('tab');
			this._sectionFilter = params.get('section') || '';
		}
		return Promise.all([
			hfui.rpc.status(this._sectionFilter).then(function(res) {
				var data = hfui.unwrapData(res);
				if (!data || res.ok === false || data.ok === false || data.nft_ok == null)
					return { ok: false, error: (data && data.error) || (res && res.output) };
				return { ok: true, data: data };
			}).catch(function(err) {
				return { ok: false, error: err };
			}),
			hfui.rpc.history().then(function(res) {
				return { ok: true, data: hfui.unwrapData(res) };
			}).catch(function(err) {
				return { ok: false, error: err };
			}),
			hfui.rpc.delayHistory().then(function(res) {
				return { ok: true, data: hfui.unwrapData(res) };
			}).catch(function(err) {
				return { ok: false, error: err };
			}),
			hfui.rpc.listRoutes().then(function(res) {
				return { ok: true, data: hfui.channelNamesFrom(res), routes:(hfui.unwrapData(res) || {}).sections };
			}).catch(function() {
				return { ok: false };
			}),
			// Subscription metadata changes slowly. Avoid spawning a process every five seconds.
			Date.now() - this._subscriptionsAt < 60000 ? null : hfui.rpc.subscriptionStatus().then(function(res) {
				return { ok: res && res.ok !== false, data: hfui.unwrapData(res) };
			}).catch(function() { return null; })
		]);
	},

	buildSwitchCard: function() {
		var self = this;
		if (this._lastStatus && this._lastStatus.service_disabled)
			return hfui.buildStatusPill(hfui.overallState(this._lastStatus));
		if (hfui.sectionDisabled(this._lastStatus, this._sectionFilter))
			return E('div', { 'class': 'hf-ent-card' }, _('Секция выключена. Включите её перед переключением каналов.'));
		return E('div', { 'class': 'hf-ent-card', 'id': 'hf-switch-block' }, [
			E('p', { 'class': 'hf-ent-card__title' }, _('Переключить вручную')),
			E('div', { 'class': 'hf-mon-switch' }, [
				E('div', {}, [
					E('label', {for:'hf-switch-section'}, _('Секция')),
					E('select', { 'id': 'hf-switch-section', 'class': 'cbi-input-select',
						'change': ui.createHandlerFn(self, function(ev) {
							return self.selectSection(ev.target.value);
						})
					})
				]),
				E('div', {}, [
					E('label', {for:'hf-switch-outbound'}, _('Канал')),
					E('select', { 'id': 'hf-switch-outbound', 'class': 'cbi-input-select',
						'change': function(ev) { self._switchTarget = ev.target.value; }
					})
				]),
				E('button', {
					'id': 'hf-switch-apply', 'class': 'btn cbi-button cbi-button-apply',
					'click': ui.createHandlerFn(self, function() {
						var section = document.getElementById('hf-switch-section');
						var outbound = document.getElementById('hf-switch-outbound');
						if (!section || !outbound || !outbound.value)
							return Promise.resolve();
						var fo = self._lastStatus && self._lastStatus.failover;
						if (fo && fo.policy === 'fastest') {
							ui.addNotification(null, E('p', {}, _('В режиме «Самый быстрый канал» канал выбирается сам, вручную переключить нельзя.')), 'warning');
							return Promise.resolve();
						}
						hfui.showModal(_('Переключить канал'), [
							E('p', {}, _('Направить трафик секции «%s» через:').format(section.value)),
							E('p', {}, E('strong', {}, hfui.tagTitle(outbound.value, self._lastStatus)))
						], function() {
							return hfui.rpc.switchProxy(section.value, outbound.value).then(function(res) {
								var ok = res && res.ok !== false && !(res.data && res.data.ok === false);
								ui.addNotification(null, E('p', {},
									ok ? _('Переключено') : (res && res.data && res.data.error) || _('Ошибка')),
									ok ? 'info' : 'danger');
								if (ok)
									return self.refreshAll();
							}).catch(function(err) {
								ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
							});
						});
						return Promise.resolve();
					})
				}, _('Переключить'))
			])
		]);
	},

	buildToolsPanel: function() {
		var self = this;
		return E('div', { 'class': 'hf-ent-card' }, [
			E('p', { 'class': 'hf-ent-card__title' }, _('Проверки и данные')),
			E('div', { 'class': 'hf-ent-tools' }, [
				E('button', {
					'class': 'btn cbi-button cbi-button-save',
					'id': 'hf-btn-probe',
					'disabled': hfui.sectionDisabled(self._lastStatus, self._sectionFilter) ? '' : null,
					'click': ui.createHandlerFn(self, function() { return self.runHealthProbe(); })
				}, _('Проверить каналы сейчас')),
				E('button', {
					'class': 'btn cbi-button cbi-button-action',
					'click': ui.createHandlerFn(self, function() {
						return hfui.rpc.globalCheck().then(function(res) {
							var items = hfui.parseChecklist(res);
							ui.addNotification(null, hfui.renderChecklist(items),
								items.length && res && res.ok !== false && items.every(function(x) { return x.ok; }) ? 'info' : 'danger');
						});
					})
				}, _('Полная проверка')),
				E('button', {
					'class': 'btn cbi-button cbi-button-action',
					'click': ui.createHandlerFn(self, function() {
						return hfui.rpc.checkFakeip().then(function(res) {
							var items = hfui.parseChecklist(res);
							ui.addNotification(null, hfui.renderChecklist(items),
								items.length && items.every(function(x) { return x.ok; }) ? 'info' : 'danger');
						});
					})
				}, _('Проверить DNS движка')),
				E('button', {
					'type': 'button', 'class': 'btn cbi-button cbi-button-action',
					'id': 'hf-btn-metrics', 'click': showMetrics
				}, _('Метрики Prometheus')),
				E('button', {
					'class': 'btn cbi-button cbi-button-neutral',
					'click': ui.createHandlerFn(self, function() {
						return exportHistoryFile().catch(function(err) {
							ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
						});
					})
				}, _('Экспорт журнала')),
				E('button', {
					'class': 'btn cbi-button cbi-button-neutral',
					'click': ui.createHandlerFn(self, function() {
						try {
							hfui.clearDelayHistoryLocal();
						} catch (err) {
							ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
							return Promise.resolve();
						}
						ui.addNotification(null, E('p', {}, _('История в браузере очищена. Замеры на роутере сохранены.')), 'info');
						return Promise.resolve();
					})
				}, _('Очистить историю задержек в браузере'))
			])
		]);
	},

	buildBoard: function(section) {
		var self = this, compact = this._activeTab === 'overview';
		var key = 'board.' + section + '.' + this._activeTab;
		function select(name, label, items) {
			var el = E('select', { 'class':'cbi-input-select', 'aria-label':label }, items.map(function(pair) {
				return E('option', { value:pair[0] }, pair[1]);
			}));
			el.value = hfui.preference(key + name);
			if (el.selectedIndex < 0) el.selectedIndex = 0;
			el.addEventListener('change', function() { hfui.preference(key + name, el.value); draw(); });
			return el;
		}
		var search = E('input', { type:'search', 'class':'cbi-input-text', 'aria-label':_('Поиск канала'), placeholder:_('Канал или сервис…') });
		search.value = hfui.preference(key + '.search');
		search.addEventListener('input', function() { hfui.preference(key + '.search', search.value); draw(); });
		var groups = [['all',_('Все каналы')],['excluded',_('Исключённые')],['bad',_('Со сбоями')],['bound',_('Для сервисов')],['up',_('На связи')],['na',_('Не проверены')]];
		if (compact) groups.unshift(['top',_('Важные')]);
		var group = select('.group',_('Показать'),groups);
		var sort = select('.sort',_('Сортировка'),[['priority',_('По важности')],['delay',_('По задержке')],['stability',_('По стабильности')],['name',_('По названию')]]);
		var source = select('.source',_('Подписки'),[['all',_('Все подписки')]]);
		var stats = E('div', { 'class':'hf-statline' });
		var warning = E('div', { 'class':'hf-explain', role:'status' });
		var technical = E('div'), rows = E('div', { 'class':'hf-rows' }), count = E('span', { 'class':'hf-dim','aria-live':'polite' });
		var probe = E('button', { type:'button', 'class':'btn cbi-button cbi-button-action', id:'hf-btn-probe-overview',
			click:ui.createHandlerFn(self,function() { return self.runHealthProbe(); }) }, _('Проверить сейчас'));
		var more = E('button', { type:'button','class':'btn cbi-button',click:function() {
			group.value = 'all'; group.dispatchEvent(new Event('change')); group.focus();
		} },_('Все каналы'));
		var index = new Map(), entries = [], sourceStamp = '';
		function draw() {
			var needle = search.value.trim().toLowerCase();
			var filtered = entries.filter(function(x) {
				if (source.value !== 'all' && !x.sources.some(function(src) { return String(src.number) === source.value; })) return false;
				if (needle && x.text.toLowerCase().indexOf(needle) < 0) return false;
				switch (group.value) {
				case 'excluded': return x.excluded;
				case 'bound': return x.bound;
				case 'bad': return x.bad;
				case 'up': return x.status === 'up';
				case 'na': return x.status === 'unknown';
				default: return true;
				}
			}).sort(function(a,b) {
				if (sort.value === 'delay') return a.delay === b.delay ? 0 : a.delay - b.delay;
				if (sort.value === 'stability') return b.score - a.score;
				if (sort.value === 'name') return a.name.localeCompare(b.name);
				return a.rank - b.rank;
			});
			// Keep expanded channels visible when polling changes the ranking.
			var shown = group.value === 'top' ? filtered.filter(function(x,i) {
				var row = index.get(x.key);
				return i < 5 || (row && (row.open || row.contains(document.activeElement)));
			}) : filtered;
			more.hidden = shown.length === filtered.length;
			var text = _('Показано %d из %d').format(shown.length,entries.length);
			if (text !== count.textContent) count.textContent = text;
			var visible = new Set(shown.map(function(x) { return x.key; }));
			index.forEach(function(node,id) { if (!visible.has(id)) node.remove(); });
			shown.forEach(function(x,i) {
				var node = index.get(x.key);
				if (!node) {
					node = E('details',{},[E('summary'), E('div',{'class':'hf-row-detail'})]);
					node.dataset.channel = x.key;
					index.set(x.key,node);
				}
				if (node.stamp !== x.stamp) {
					node.firstChild.replaceChildren(E('strong',{},x.name),E('span',{},x.role),E('span',{},x.ms),
						E('span',{'class':'hf-dim','data-label':_('Успешные проверки')},x.percent),E('span',{'class':'hf-' + x.color},x.state));
					var detail = node.lastChild;
					var restoreFocus = detail.contains(document.activeElement);
					detail.replaceChildren(E('span',{},x.detail),E('span',{},x.history),hfui.buildSparklineSVG(x.key,self._lastDelayHistory));
					if (x.canExclude) {
						var action = x.excluded ? _('Вернуть в выбор') : _('Исключить из выбора');
						detail.appendChild(E('button', {type:'button','class':'btn cbi-button cbi-button-action hf-channel-toggle',
							'aria-label':action + ' · ' + x.name, disabled:x.last ? '' : null,
							click:function() { confirmExclusion(self, section, x); }
						},action));
						if (restoreFocus && !x.last) detail.lastChild.focus({preventScroll:true});
						if (x.last) detail.appendChild(E('span',{},_('Оставьте хотя бы один сервер для выбора.')));
					}
					node.stamp = x.stamp;
				}
				if (rows.children[i] !== node) {
					var focused = document.activeElement === node.firstChild;
					rows.insertBefore(node,rows.children[i] || null);
					if (focused) node.firstChild.focus({preventScroll:true});
				}
			});
		}
		this._updateBoard = function() {
			var data = self._lastStatus, ctrl = hfui.controllerForSection(data,section) || {};
			var active = hfui.activeChannelTag(data,section);
			var sec = (self._routes || []).find(function(s) { return s.name === section; }) || {};
			var remaining = (sec.channels || []).filter(function(c) { return c.can_exclude && !c.excluded; }).length;
			var sources = new Map(), up = 0, down = 0, impacted = new Set();
			entries = (self._channelData || data.channels || []).filter(function(ch) { return ch.type !== 'urltest'; }).map(function(ch) {
				var pos = /-(\d+)-out$/.exec(ch.name);
				var c = (sec.channels || []).find(function(item) {
					return item.tag ? item.tag === ch.name : pos && Number(item.index) === Number(pos[1]);
				}) || {};
				var src = (sec.link_sources || {})[c.index || (pos && pos[1])] || [];
				src.forEach(function(s) { sources.set(s.number,hfui.subscriptionLabel(s.number,s.title)); });
				var lists = (sec.lists || []).filter(function(l) { return c.id && l.channel === c.id; }).map(function(l) { return l.title || l.key; });
				var status = hfui.channelAliveState(ch,self._channelsProbed,ctrl,data);
				if (status === 'up') up++;
				if (status === 'down') { down++; lists.forEach(function(l) { impacted.add(l); }); }
				var history = hfui.channelStats(self._lastDelayHistory,ch.name);
				var delay = ch.delay_ms > 0 ? ch.delay_ms : Infinity;
				var current = !c.excluded && !sec.balance && hfui.proxyRunning(data) && active === ch.name;
				var name = c.name ? (c.index ? '№' + c.index + ' · ' : '') + hfui.routeLabel(sec,c) : hfui.channelTitle(ch);
				var role = [current ? (status === 'up' ? _('Активный') : _('Выбран')) : '',lists.join(', ')].filter(Boolean).join(' · ') || (c.excluded ? _('Только проверки') : _('Пул секции'));
				var x = { key:ch.name, name:name, role:role, id:c.id, excluded:!!c.excluded, lists:lists,
					canExclude:!!c.can_exclude && !data.service_disabled && (!L.hasViewPermission || L.hasViewPermission()),
					last:!c.excluded && remaining <= 1, bound:!!lists.length, status:status,
					bad:status === 'down' || !!(history && history.outages), sources:src,
					rank:current ? 0 : lists.length && status === 'down' ? 1 : lists.length ? 2 : status === 'down' ? 3 : 4,
					state:status === 'up' ? _('на связи') : status === 'down' ? _('нет связи') : _('не проверен'),
					color:status === 'up' ? 'good' : status === 'down' ? 'fail' : 'unknown',
					text:[name,role,ch.name,hfui.sourceLabel(src)].join(' '), delay:delay, ms:isFinite(delay) ? delay + ' ' + _('мс') : '—',
					score:history ? history.percent : -1, percent:history ? history.percent + '% · ' + history.passed + '/' + history.total : _('Нет замеров'),
					detail:[hfui.sourceLabel(src),ch.name,hfui.protoLabel(ch.type),ch.detail ? hfui.statusMessage(ch.detail) : ''].filter(Boolean).join(' · '),
					history:history ? history.text : '' };
				var points = hfui.delayPointsFromServer(self._lastDelayHistory,ch.name);
				x.stamp = JSON.stringify([x,points && points[points.length - 1]]);
				return x;
			});
			var ids = new Set(entries.map(function(x) { return x.key; }));
			index.forEach(function(node,id) { if (!ids.has(id)) { node.remove(); index.delete(id); } });
			var stamp = JSON.stringify(Array.from(sources));
			if (sourceStamp !== stamp) {
				var val = sourceStamp ? source.value : hfui.preference(key + '.source');
				sourceStamp = stamp;
				while (source.options.length > 1) source.remove(1);
				sources.forEach(function(label,id) { source.appendChild(E('option',{value:String(id)},label)); });
				source.value = val;
				if (source.selectedIndex < 0) source.selectedIndex = 0;
				source.hidden = !sources.size;
			}
			var current = entries.find(function(x) { return x.key === active && hfui.proxyRunning(data); });
			function metric(label,value,hint) {
				return E('div',{},[E('small',{},label),E('strong',{},value),E('small',{},hint)]);
			}
			var event = (self._lastHistory || []).slice().reverse().find(function(ev) { return (ev.section || ev.Section) === section; });
			var when = ctrl.last_switch_at || (event && (event.time || event.Time));
			var reason = ctrl.last_switch_reason || (event && (event.reason || event.Reason));
			var unconfirmed = !sec.balance && current && current.status !== 'up';
			stats.replaceChildren(metric(unconfirmed ? _('Выбранный канал') : _('Сейчас через'),sec.balance ? _('Делить по каналам') : current ? current.name : (hfui.proxyRunning(data) && hfui.tagTitle(active,data)) || _('Нет данных'),
				sec.balance ? '' : [hfui.policyName(ctrl.policy || (data.failover || {}).policy),(unconfirmed ? current.state : current && current.ms)].filter(Boolean).join(' · ')),
				metric(_('Каналы на связи'),up + ' / ' + entries.length,
					data.failover && data.failover.urltest_paused && data.failover.section === section
						? _('Проверки на паузе, показаны последние результаты')
						: _('Нет связи — %d, без проверки — %d').format(down,entries.length-up-down)),
				metric(_('Последнее переключение'),when ? hfui.formatEventTime(when) : _('не было'),reason ? hfui.switchReason(reason) : ''));
			var note = '';
			if (impacted.size) note = _('Проверьте резерв для сервисов') + ' — ' + Array.from(impacted).join(', ');
			if (warning.textContent !== note) warning.textContent = note;
			warning.hidden = !note;
			if (technical.parentNode && technical.parentNode.open) updateTechnical();
			draw();
		};
		function updateTechnical() {
			var focused = Array.from(technical.querySelectorAll('summary')).indexOf(document.activeElement);
			var expanded = Array.from(technical.querySelectorAll('details')).map(function(node){return node.open;});
			technical.replaceChildren(hfui.buildMetricCards(self._lastStatus,section),hfui.buildFailoverPanels(self._lastStatus,section));
			Array.from(technical.querySelectorAll('details')).forEach(function(node,i){node.open = !!expanded[i];});
			var target = technical.querySelectorAll('summary')[focused];
			if (target) target.focus({preventScroll:true});
		}
		this._updateBoard();
		return E('div',{},[compact ? stats : E('h3',{},_('Все каналы')),warning,compact ? hfui.routeLookup() : '',
			E('div',{'class':'hf-sheet'},[
				E('div',{'class':'hf-flex'},[search,group,source,sort,probe]),
				E('div',{'class':'hf-colheads hf-dim'},[_('Канал'),_('Назначение'),_('Задержка'),_('Успешные проверки'),_('Состояние')].map(function(t){return E('span',{},t);})),
				rows,E('div',{'class':'hf-flex'},[count,more])
			]),
			E('details',{'class':'hf-sheet',toggle:function(ev){if(ev.target.open)updateTechnical();}},[E('summary',{},_('Подробная диагностика')),technical])]);
	},

	renderMonitor: function() {
		var self = this;
		var root = this._monRoot;

		if (!root)
			return;

		var section = self._sectionFilter;
		if (!section && self._lastStatus) {
			if (self._lastStatus.failover && self._lastStatus.failover.section)
				section = self._lastStatus.failover.section;
			else if (self._lastStatus.controller && self._lastStatus.controller.length)
				section = self._lastStatus.controller[0].section;
		}

		var content;
		if (this._loadError) {
			self._layout = null;
			content = hfui.buildErrorBanner(this._loadError);
		} else {
			var disabled = hfui.sectionDisabled(this._lastStatus, section);
			var tabs = [
				{ id: 'overview', label: _('Сводка') },
				{ id: 'channels', label: _('Каналы') },
				{ id: 'events', label: _('Переключения') },
				{ id: 'tools', label: _('Инструменты') }
			];
			var tabBar = hfui.buildTabBar(tabs, self._activeTab, function(id) {
				self._activeTab = id;
				self.saveLocation();
				self.renderMonitor();
				root.querySelector('#hf-tab-' + id).focus({preventScroll:true});
			});
			var hero = hfui.buildStatusHero(this._lastStatus, {
				section: section,
				primaryError: primaryErrorForSection(this._lastStatus, section)
			});
			var tabBody;

			var state = hfui.overallState(self._lastStatus,section);
			var showHero = !disabled && (state === 'down' || state === 'unknown' || (state === 'degraded' &&
				((self._lastStatus.errors || []).length || self._lastStatus.fakeip_ok === false || primaryErrorForSection(self._lastStatus,section))));
			var signature = [section, disabled ? state : '', self._activeTab, (self._lastStatus.failover || {}).policy].join('/');
			if (self._layout === signature && root.firstChild) {
				var banner = root.querySelector('.hf-banner-slot');
				banner.replaceChildren();
				if (showHero) banner.appendChild(hero);
				if (self._updateBoard) self._updateBoard();
				if (self._activeTab === 'events')
					root.querySelector('.hf-event-list').replaceChildren(hfui.buildHistoryTable(self._lastHistory || [],section,self._historyLimit,self._lastStatus));
				if (self._header) self._header.setPills(self.headerPills());
				return;
			}
			self._updateBoard = null;
			self._layout = signature;
			if (self._activeTab === 'events') {
				tabBody = E('div', { 'class': 'hf-mon-section' }, [
					E('div', { 'class': 'hf-ent-section-head' }, [
						E('h3', {}, _('Последние переключения')),
						E('label', { 'style': 'font-size:12px;' }, [
							_('Показать') + ' ',
							E('select', {
								'class': 'cbi-input-select',
								'change': ui.createHandlerFn(self, function(ev) {
									self._historyLimit = parseInt(ev.target.value, 10) || 15;
									self.renderMonitor();
								})
							}, [
								E('option', { 'value': '15', 'selected': self._historyLimit === 15 ? '' : null }, '15'),
								E('option', { 'value': '50', 'selected': self._historyLimit === 50 ? '' : null }, '50')
							])
						])
					]),
					E('div',{'class':'hf-event-list'},hfui.buildHistoryTable(this._lastHistory || [], section, self._historyLimit, this._lastStatus))
				]);
			} else if (self._activeTab === 'tools') {
				tabBody = E('div', {}, [
					self.buildToolsPanel(),
					((self._lastStatus.failover || {}).policy === 'fastest' ? E('p',{},_('В режиме «Самый быстрый канал» канал выбирается сам, вручную переключить нельзя.')) : self.buildSwitchCard())
				]);
			} else {
				tabBody = self._lastStatus.service_disabled ? hero : disabled ? E('div', { 'class': 'hf-panel' }, _('Каналы выключенной секции не проверяются и не учитываются как недоступные.')) : self.buildBoard(section);
			}
			var banner = E('div', { 'class':'hf-banner-slot' });
			if (showHero) banner.appendChild(hero);
			content = E('div', {}, [tabBar,banner,E('div', { id:'hf-monitor-panel',role:'tabpanel','aria-labelledby':'hf-tab-' + self._activeTab }, tabBody)]);
		}

		hfui.emptyNode(root);
		root.appendChild(content);
		if (self._activeTab === 'overview' || self._activeTab === 'tools')
			self.updateSwitchPanel();

		if (self._header)
			self._header.setPills(self.headerPills());
	},

	updateSectionPicker: function() {
		var el = document.getElementById('hf-section-picker');
		if (!el || !this._lastStatus)
			return;
		var opts = hfui.sectionOptions(this._lastStatus.controller,
			this._lastStatus.failover && this._lastStatus.failover.section, this._lastStatus.sections);
		if (el.dataset.options === JSON.stringify(opts) && el.value === this._sectionFilter) return;
		el.dataset.options = JSON.stringify(opts);
		while (el.firstChild)
			el.removeChild(el.firstChild);
		opts.forEach(function(s) {
			el.appendChild(E('option', { 'value': s, 'selected': s === this._sectionFilter ? '' : null }, s));
		}.bind(this));
		if (!this._sectionFilter && opts.length)
			this._sectionFilter = opts[0];
		el.style.display = opts.length > 1 ? '' : 'none';
	},

	updateSwitchPanel: function() {
		var secEl = document.getElementById('hf-switch-section');
		var outEl = document.getElementById('hf-switch-outbound');
		if (!secEl || !outEl)
			return;
		this._switchSectionEl = secEl;
		this._switchOutboundEl = outEl;
		var data = this._lastStatus;
		var opts = hfui.sectionOptions(data && data.controller, data && data.failover && data.failover.section, data && data.sections);
		var excluded = ((this._routes || []).find(function(s) { return s.name === this._sectionFilter; },this) || {}).channels || [];
		var skip = new Set(excluded.filter(function(c) { return c.excluded; }).map(function(c) { return c.tag; }));
		var stamp = JSON.stringify([opts,Array.from(skip),this._sectionFilter,data && data.failover && data.failover.policy,(data && data.channels || []).map(function(c) {return [c.name,hfui.channelTitle(c)];})]);
		if (secEl.dataset.options === stamp) return;
		secEl.dataset.options = stamp;
		while (secEl.firstChild)
			secEl.removeChild(secEl.firstChild);
		opts.forEach(function(s) {
			secEl.appendChild(E('option', { 'value': s, 'selected': s === this._sectionFilter ? '' : null }, s));
		}.bind(this));
		if (!this._sectionFilter && opts.length)
			this._sectionFilter = opts[0];
		while (outEl.firstChild)
			outEl.removeChild(outEl.firstChild);
		var channels = (this._channelData || (data && data.channels) || []).filter(function(c) { return !skip.has(c.name); });
		var policy = data && data.failover && data.failover.policy;
		var fastest = policy === 'fastest';
		for (var i = 0; i < channels.length; i++) {
			var ch = channels[i];
			if (!ch.name)
				continue;
			outEl.appendChild(E('option', { 'value': ch.name }, hfui.channelTitle(ch)));
		}
		if (this._switchTarget && channels.some(function(ch) { return ch.name === this._switchTarget; }, this))
			outEl.value = this._switchTarget;
		outEl.disabled = fastest || !outEl.value;
		var apply = document.getElementById('hf-switch-apply');
		if (apply) {
			apply.disabled = outEl.disabled;
			if (fastest)
				apply.title = _('В режиме «Самый быстрый канал» канал выбирается сам, вручную переключить нельзя.');
		}
	},

	applyLoadResults: function(results) {
		if (results[0] && results[0].ok) {
			this._lastStatus = results[0].data;
			this._lastRefreshTime = new Date().toLocaleTimeString();
			if (this._lastStatus.failover && this._lastStatus.failover.section)
				this._sectionFilter = this._lastStatus.failover.section;
			this._channelData = null;
			this._channelsProbed = false;
			this._loadError = null;
			hfui.recordDelayHistoryLocal(this._lastStatus.channels || []);
		} else {
			this._lastStatus = null;
			this._loadError = results[0] && results[0].error
				? String(results[0].error.message || results[0].error)
				: _('не удалось получить статус');
		}
		if (results[1] && results[1].ok)
			this._lastHistory = Array.isArray(results[1].data) ? results[1].data : [];
		else if (!this._lastHistory)
			this._lastHistory = [];
		if (results[2] && results[2].ok)
			this._lastDelayHistory = results[2].data;
		if (results[3] && results[3].ok && Array.isArray(results[3].routes)) {
			this._routes = results[3].routes;
			hfui.setChannelNames(results[3].data);
		}
		if (results[4] && results[4].ok) {
			this._subscriptions = results[4].data;
			this._subscriptionsAt = Date.now();
		}
	},

	headerPills: function() {
		var data = this._lastStatus;
		var pills = [ hfui.buildStatusPill(hfui.overallState(data, this._sectionFilter)) ];
		pills = pills.concat(subscriptionWarnings(this._subscriptions, Date.now()));
		var tag = hfui.activeChannelTag(data, this._sectionFilter);
		if (tag && !hfui.selectedChannelDown(data, this._sectionFilter) && (!this._monRoot || this._activeTab === 'tools' || this._activeTab === 'events') && hfui.proxyRunning(data))
			pills.push(hfui.pill(_('Сейчас через: %s').format(hfui.tagTitle(tag, data)), 'plain'));
		var meta = hfui.buildEnterpriseMeta(data);
		if (meta)
			pills.push(meta);
		if (this._lastRefreshTime)
			pills.push(hfui.pill(_('Обновлено в %s').format(this._lastRefreshTime), 'plain', _('Страница обновляется каждые 5 секунд')));
		return pills;
	},

	selectSection: function(name) {
		this._sectionFilter = name;
		this.saveLocation();
		this._switchTarget = '';
		this._channelsProbed = false;
		this._channelData = null;
		this._lastStatus = null;
		hfui.emptyNode(this._monRoot);
		this._header.setPills([]);
		var picker = document.getElementById('hf-section-picker');
		if (picker)
			picker.value = name;
		return this.refreshAll();
	},

	refreshAll: function() {
		var self = this;
		var id = ++self._requestId;
		return self.load().then(function(results) {
			if (id !== self._requestId)
				return;
			if (!results[0].ok && self._sectionFilter && /section .* not found/.test(results[0].error || ''))
				return self.selectSection('');
			self.applyLoadResults(results);
			self.renderMonitor();
			self.updateSectionPicker();
			self.updateSwitchPanel();
			// Live probe only on user action (saves RAM on low-memory routers).
		}).catch(function(err) {
			if (id !== self._requestId) return;
			self._loadError = String(err.message || err);
			self.renderMonitor();
		});
	},

	runHealthProbe: function() {
		var self = this;
		if (!self._lastStatus || hfui.sectionDisabled(self._lastStatus, self._sectionFilter))
			return Promise.resolve();
		if (self.healthBusy)
			return Promise.resolve();
		self.healthBusy = true;
		var btn = document.getElementById('hf-btn-probe') ||
			document.getElementById('hf-btn-probe-overview');
		if (btn)
			btn.disabled = true;
		var section = self._sectionFilter;
		var id = ++self._requestId;
		return hfui.rpc.health(section).then(function(res) {
			if (id !== self._requestId || section !== self._sectionFilter)
				return;
			var data = hfui.unwrapData(res);
			if (!data || res.ok === false || data.ok === false || data.nft_ok == null)
				throw new Error((data && data.error) || (res && res.output) || _('не удалось получить статус'));
			self._lastStatus = data;
			self._lastRefreshTime = new Date().toLocaleTimeString();
			self._channelData = data && data.channels;
			self._channelsProbed = !hfui.sectionDisabled(data, section);
			hfui.recordDelayHistoryLocal(data.channels || []);
			return hfui.rpc.delayHistory().then(function(dh) {
				if (id === self._requestId) self._lastDelayHistory = hfui.unwrapData(dh);
			}).catch(function() {});
		}).then(function() {
			if (id !== self._requestId) return;
			self.renderMonitor();
			self.updateSwitchPanel();
		}).catch(function(err) {
			if (id !== self._requestId) return;
			ui.addNotification(null, E('p', {}, String(err.message || err)), 'danger');
		}).finally(function() {
			self.healthBusy = false;
			if (btn)
				btn.disabled = false;
		});
	},

	render: function(loadResults) {
		var self = this;
		if (self._sectionFilter && loadResults && !loadResults[0].ok && /section .* not found/.test(loadResults[0].error || '')) {
			self._sectionFilter = '';
			self.saveLocation();
			return self.load().then(function(res){return self.render(res);});
		}
		self.applyLoadResults(loadResults || [{ ok: false }, { ok: false }, { ok: false }]);

		var root = E('div', { 'id': 'hf-mon-root' });
		self._monRoot = root;
		self.renderMonitor();

		self._header = hfui.pageHeader({
			title: _('Обзор'),
			pills: [],
			actions: [
				hfsetup.button(),
				E('select', {
					'id': 'hf-section-picker', 'aria-label':_('Секция маршрутизации'),
					'class': 'cbi-input-select',
					'title': _('Секция маршрутизации'),
					'style': 'width:auto;',
					'change': ui.createHandlerFn(self, function(ev) {
						return self.selectSection(ev.target.value);
					})
				}),
				E('button', {
					'class': 'btn cbi-button cbi-button-action',
					'id': 'hf-btn-refresh',
					'click': ui.createHandlerFn(self, function() { self._subscriptionsAt = 0; return self.refreshAll(); })
				}, _('Обновить'))
			]
		});
		self._header.setPills(self.headerPills());

		// The selects are looked up by id, so fill them once the page is in the DOM.
		window.setTimeout(function() {
			self.updateSectionPicker();
			self.updateSwitchPanel();
			hfsetup.auto();
		}, 0);
		var box = E('div', { 'class': 'hf-page hf-mon' }, [ self._header, root ]);

		hfui.injectStyles(box);
		self.updateSectionPicker();
		self.updateSwitchPanel();

		poll.add(function() {
			if (self.healthBusy) return Promise.resolve();
			self._pollCountdown = 5;
			return self.refreshAll().then(function() {
				self._pollCountdown = 5;
			});
		}, 5);

		return box;
	}
});
