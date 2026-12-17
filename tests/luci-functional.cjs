// Run the same view functions LuCI loads, with UCI and RPC isolated in memory.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const cfg = {
	lr_main_youtube: {section: 'main', lists: ['youtube'], enabled: '0', channel: 'block'},
	group: {section: 'main', lists: ['youtube', 'unknown', 'user:work'], channel: 'block'},
	custom: {section: 'main', lists: ['music'], channel: 'direct', note: 'keep'},
	unrelated: {section: 'office', lists: ['youtube'], channel: 'direct'}
};
const calls = {};
const ctx = vm.createContext({
	_: s => s, view: {extend: x => x}, baseclass: {extend: x => x},
	rpc: {declare: ({method}) => (...args) => calls[method](...args)},
	uci: {
		sections: (_, type, cb) => Object.keys(cfg).forEach(key => cb({...cfg[key], '.name': key})),
		get: (_, name) => cfg[name],
		set: (_, name, key, val) => cfg[name][key] = structuredClone(val),
		remove: (_, name) => delete cfg[name],
		add: (_, type, name) => { assert(!cfg[name]); cfg[name] = {}; }
	},
	ui: {addNotification() {}}, L: {env: {}}, confirm: () => true,
	E: (tag, attrs, children) => ({tag, attrs, children, appended:[], appendChild(child) {this.appended.push(child);}})
});
vm.runInContext('String.prototype.format = function(...args) { return this.replace(/%[sd]/g, () => args.shift()); };', ctx);
function load(name) {
	const file = 'luci/root/www/luci-static/resources/' + name + '.js';
	return vm.runInContext('(function(){' + fs.readFileSync(file, 'utf8') + '\n})()', ctx);
}
const hf = ctx.hfui = load('hybrid-failover/hf-ui');
const wizard = vm.runInContext('(function(){' + fs.readFileSync('luci/root/www/luci-static/resources/hybrid-failover/hf-setup.js', 'utf8')
	.split('return baseclass.extend(')[0] + 'return {data, showFailure, slotPicker};})()', ctx);
{
	const original = ctx.E;
	ctx.E = (...args) => Object.assign(original(...args), {
		addEventListener() {}, replaceChildren() { this.appended = []; }
	});
	const account = {router_slots:[1,2], active_device_count:6, max_device_count:7,
		available_countries:['nl','no','de'].map(server_country_code => ({server_country_code,available_protocols:['awg']}))};
	const picker = wizard.slotPicker(account, ['nl','no'], () => 'awg', () => '');
	assert.equal(picker.count.value, '2');
	assert.deepEqual(picker.count.appended.map(o => o.disabled), [false,false,false,true,true,true,true]);
	picker.count.value = '3';
	picker.update();
	assert.equal(picker.values().length, 1);
	picker.count.value = '1';
	picker.update();
	assert.equal(picker.values().length, 0);
	ctx.E = original;
}
function setupFailure(reply) {
	const view = {items:[], appendChild(el) { this.items.push(el.children); }, focus() {}};
	assert.throws(() => wizard.data({ok:true, data:reply}), e => { wizard.showFailure(view,e); return true; });
	return view.items.join(' ');
}
const reason = setupFailure({error:'packages',issues:['missing_crontab','nft_tproxy','constructor','private']});
assert.match(reason,/crontab/);
assert.match(reason,/kmod-nft-tproxy/);
assert.doesNotMatch(reason,/nft_socket|private|constructor/);
assert.match(setupFailure({error:'packages'}), /LuCI/);
assert.match(setupFailure({error:'amnezia_api'}), /API Amnezia.*AmneziaWG.*Xray/);
assert.match(setupFailure({error:'rolled_back',issues:['enable']}), /Вернул прежние настройки.*автозапуск/);
assert.match(setupFailure({error:'restore',issues:['engine']}), /Не удалось подтвердить.*28 секунд/);
assert.doesNotMatch(setupFailure({error:'https:\/\/private'}), /private/);
assert.match(setupFailure({error:'amnezia_limit'}), /мест нет/);
assert.match(setupFailure({error:'amnezia_network'}), /DNS/);
assert.match(setupFailure({error:'amnezia_expired'}), /истекла/);
const chosen = {engine_running:true, active_outbound:'glob-1-out', channels:[{name:'glob-1-out',available:false}]};
assert.equal(hf.selectedChannelDown(chosen,'glob'),true);
chosen.channels[0].available = true;
assert.equal(hf.selectedChannelDown(chosen,'glob'),false);
assert.equal(hf.routeLabel({}, {name:'vpn ' + 'a'.repeat(140)}), 'Amnezia');
assert.equal(hf.parseLink('amneziawg://Private').host,'');
ctx.hflists = load('hybrid-failover/hf-lists');
const view = name => load('view/hybrid-failover/' + name);
const prometheusText = vm.runInContext('(' + fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/dashboard.js', 'utf8')
	.match(/function prometheusText\(sample\) \{[^]*?\n\}/)[0] + ')', ctx);
const acl = JSON.parse(fs.readFileSync('luci/root/usr/share/rpcd/acl.d/luci-app-hybrid-failover.json'))['luci-app-hybrid-failover'];
assert(acl.read.ubus['hybrid-failover'].includes('channel_metrics'));
assert.equal(typeof hf.rpc.channelMetrics, 'function');
const probe = {delay:125, checked:99, up:true, paused:false, rx:12, tx:0, conns:3, active:1, rx_rate:2, tx_rate:0, new_rate:25};
const sample = {running:true, fresh:true, updated:100, channels:{
	'main/a':probe, 'main/b':{...probe, held:true, paused:true, excluded:true, name:'West "A"', subscription:'Lab'},
	'office/c':{...probe, delay:-1, up:false}, 'office/d':{delay:0, up:false, private:'hidden'}
}};
const prom = prometheusText(sample);
const collector = fs.readFileSync('luci/root/usr/share/ucode/node-exporter/lib/hybrid_failover.uc', 'utf8');
const fields = [...collector.matchAll(/(gauge|counter)\((prefix \+ )?"([^"]+)", "([^"]+)"\)/g)];
assert.equal(fields.length, 17);
for (const [, type, prefix, suffix, help] of fields) {
	const name = (prefix ? 'hybrid_failover_channel_' : '') + suffix;
	assert(prom.includes('# HELP ' + name + ' ' + help + '\n# TYPE ' + name + ' ' + type + '\n' + name));
}
const values = key => prom.split('\n').filter(line => line.startsWith('hybrid_failover_channel_' + key + '{'))
	.map(line => line.split('} ')[1]);
assert.deepEqual(values('excluded'), ['0','1','0','0']);
assert(prom.includes('channel_info{section="main",channel="b",name="West \\"A\\"",subscription="Lab"} 1'));
assert(prom.includes('channel_info{section="main",channel="a",name="a",subscription=""} 1'));
assert(acl.write.ubus['hybrid-failover'].includes('set_channel_excluded'));
assert(!acl.read.ubus['hybrid-failover'].includes('set_channel_excluded'));
const dashboard = load('hybrid-failover/hf-grafana').dashboard();
const bundled = JSON.parse(fs.readFileSync('grafana/dashboards/hybrid-failover.json', 'utf8'));
assert.deepEqual(JSON.parse(JSON.stringify(dashboard)), bundled);
assert.equal(dashboard.panels.length, 13);
assert.equal(new Set(dashboard.panels.map(p=>p.id)).size, dashboard.panels.length);
assert(!JSON.stringify(dashboard).includes('West'));
for (const panel of dashboard.panels) {
	assert.equal(panel.datasource.uid, '$' + '{datasource}');
	for (const target of panel.targets) {
		assert(target.expr.includes('job="$job",instance="$instance"'));
		if (panel.type !== 'stat') {
			assert(target.expr.includes('on(job,instance,section,channel) group_left(name,subscription)'));
			assert(target.expr.includes('hybrid_failover_channel_info'));
		}
	}
}
assert.deepEqual(values('up'), ['1', '1', '0']);
assert.deepEqual(values('probe_success'), ['1', '0', '0']);
assert.deepEqual(values('probe_duration_seconds'), ['0.125']);
assert.deepEqual(values('probes_paused'), ['0', '1', '0', '0']);
assert.deepEqual(values('new_connections_per_second'), ['0.25', '0.25', '0.25']);
assert(prom.includes('section="office",channel="c"'));
assert(!/hidden|NaN|undefined|Infinity/.test(prom));
for (const running of [true,false]) {
	const stale = prometheusText({...sample, running, fresh:false});
	assert(stale.includes('hybrid_failover_engine_running ' + Number(running) + '\n'));
	assert(stale.endsWith('hybrid_failover_sample_fresh 0\n'));
	assert(!stale.includes('hybrid_failover_channel_'));
}
assert.throws(() => prometheusText({}));
const services = view('services');
const validSubnet = vm.runInContext('(' + fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/services.js', 'utf8')
	.match(/function validSubnet\(value\) \{[^]*?\n\}/)[0] + ')', ctx);
for (const ip of ['0.0.0.0/0', '255.255.255.255/32', '192.0.2.42']) assert(validSubnet(ip));
for (const ip of ['256.0.0.1', '192.0.2.0/33', '1.1.1.1/', '1.02.3.4','1.2.3.4/2/3']) assert(!validSubnet(ip));
cfg.extra = {section: 'main', lists: ['user:work'], channel: 'direct'};
assert.equal(ctx.hflists.readBindings('main')['user:work'].channel, 'block');
assert.equal(ctx.hflists.readBindings('office')['user:work'], undefined);
assert.equal(ctx.hflists.slug('Мои сайты'), 'moi_sayty');
delete cfg.extra;
const before = structuredClone(cfg);
const sec = {name: 'main', lists: [
	{key: 'youtube', channel: 'block'}, {key: 'user:work', channel: 'block'}, {key: 'music', channel: 'direct'}
]};
services.state = {};
const st = services.stateFor(sec);
services.writeRoutes(sec);
assert.deepEqual(cfg, before);
st.lists.youtube = 'direct';
st.lists.music = 'balance';
services.writeRoutes(sec);
assert.deepEqual(cfg.lr_main_youtube, before.lr_main_youtube);
assert.deepEqual(cfg.unrelated, before.unrelated);
assert.deepEqual(cfg.group.lists, ['unknown', 'user:work']);
assert.deepEqual(cfg.lr_main_youtube_2.lists, ['youtube']);
assert.equal(cfg.custom.note, 'keep');
assert.equal(cfg.custom.channel, 'balance');
delete st.lists['user:work'];
st.lists.youtube = 'auto';
services.writeRoutes(sec);
assert.deepEqual(cfg.group.lists, ['unknown']);
assert.deepEqual(cfg.lr_main_youtube, before.lr_main_youtube);
assert(!cfg.lr_main_youtube_2);
const status = {engine_mode:'native', engine_running:true, nft_ok:true, failover:{section:'main'},
	controller:[{section:'office', active:'office-1-out'}], channels:[{type:'socks', available:false, probed:true}]};
assert.equal(hf.controllerForSection(status,'main'), null);
assert.equal(hf.activeChannelTag(status,'main'), '');
assert.equal(hf.overallState(status,'main'), 'degraded');
assert.equal(hf.overallState({...status,channels:[...status.channels,{type:'socks',available:true,delay_ms:10}]},'main'),'degraded');
assert.equal(hf.overallState({...status,section_disabled:true},'main'),'disabled');
assert.equal(hf.overallState({...status,engine_running:false},'main'),'down');
assert.equal(hf.overallState(null),'unknown');
const off = {...status, service_disabled:true, engine_running:false, nft_ok:false};
assert.equal(hf.overallState(off),'off');
assert.equal(hf.sectionDisabled(off,'office'),true);
assert.equal(hf.activeChannelTag(off,'office'),'');
assert.equal(hf.failedChannels(off).length,0);
assert.equal(hf.overallState({...off,nft_ok:true}),'stopping');
assert.equal(hf.overallState({...off,engine_running:true}),'stopping');
const offChecks = hf.parseChecklist({data:{ok:true,report:off}});
assert.equal(offChecks.length,1);
assert(offChecks[0].ok && offChecks[0].info && offChecks[0].text.includes('выключен'));
assert(!hf.parseChecklist({report:{...off,nft_ok:true}})[0].ok);
assert(hf.parseChecklist({report:off,errors:['config error']}).some(item=>!item.ok));
const checks = hf.parseChecklist({data:{ok:true,report:{...status,channels:[...status.channels,
	{type:'urltest',available:false,probed:true},{type:'socks',available:true}]}}});
assert(checks.some(x=>!x.ok && x.text.includes('1 из 2')));
assert(!checks.some(x=>x.text==='Проверка пройдена'));
assert.equal(hf.failedChannels({...status,section_disabled:true}).length,0);
assert.equal(hf.failedChannels({...status,channels:[{available:false,detail:'no delay data'}]}).length,0);
assert.equal(hf.delayPointsFromServer({channels:{demo:[1,2]}},'demo').length,2);
assert.equal(hf.delayPointsFromServer({channels:[{tag:'demo',points:[1]}]},'demo').length,1);
const subView = fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/subscriptions.js','utf8');
const renderSubscriptions = vm.runInContext('(function(){'+subView.split('return view.extend')[0]+'return subscriptionStatusNode;})()',ctx);
const quota={configured:true,refreshed:true,sources:[{title:'Example',used:1048576,total:1073741824}],
	history:[{at:'2026-01-01T00:00:00Z',ok:true,applied:5}]};
const panel=JSON.stringify(renderSubscriptions(quota));
assert.match(panel,/Использовано 1 МБ/);
assert.match(panel,/Лимит 1 ГБ/);
assert.match(panel,/История обновлений/);
assert.doesNotMatch(JSON.stringify(renderSubscriptions({...quota,stale:true})),/Example/);
assert.equal(hf.overallState({...status,channels:[{detail:'no delay data',available:false}]},'main'), 'up');
assert.deepEqual(Array.from(hf.sectionOptions(status.controller,'main',['main','office','extra'])), ['main','office','extra']);
assert.notEqual(...[1,2].map(index => hf.routeLabel({channels:[{index:1,name:'host'},{index:2,name:'host'}]}, {index,name:'host'})));
async function actions() {
	assert.equal(hf.activeChannelTag(status), '');
	calls.global_check = async () => ({ok:true,data:{ok:true,report:status}});
	calls.validate = async () => ({ok:false,output:'bad config'});
	const result = await hf.rpc.globalCheck();
	assert.equal(result.ok, false);
	assert(hf.parseChecklist(result).some(item => !item.ok && item.text.includes('bad config')));
	const dashboard = view('dashboard');
	let pending;
	dashboard.load = () => new Promise(resolve => {pending = resolve;});
	const responses = [];
	dashboard.applyLoadResults = results => responses.push(results[0].data);
	dashboard.updateSectionPicker = dashboard.updateSwitchPanel = dashboard.renderMonitor = () => {};
	const first = dashboard.refreshAll(), finish = pending;
	const next = dashboard.refreshAll();
	pending([{ok:true,data:'next'}]); await next;
	finish([{ok:true,data:'old'}]); await first;
	assert.deepEqual(responses, ['next']);
	const update = view('update');
	calls.update_status = async () => ({data:{installed:'1.8.0',state:{state:'done',to:'1.8.0'}}});
	calls.status = async () => ({ok:true,data:status});
	update._status = await update.load();
	assert.equal(update._verified.engine_running,true);
	calls.status = async () => {throw Error('restarting');};
	update._status = await update.load();
	assert.equal(update._verified,null);
	assert.equal(update._status.installed,'1.8.0');
	update._status = {installed:'1.7.100',check:{available:true,latest:'1.7.99'}};
	assert(!update.state().available);
	update._status.check.latest = '1.7.101';
	assert(update.state().available);
	let polling = false;
	update.refresh = () => {};
	update.startPolling = () => { polling = true; };
	calls.update_apply = async () => ({ok:false,output:'failed'});
	await update.handleApply();
	assert(!polling);
	calls.update_apply = async () => ({ok:true,data:{started:true}});
	await update.handleApply();
	assert(polling);
	const bot = view('bot');
	assert.equal(bot.serviceState(null), null);
	assert.equal(bot.serviceState({}), false);
	assert.equal(bot.serviceState({'hybrid-failover-bot':{instances:{one:{running:true}}}}),true);
	console.log('LuCI routes, subnets, section isolation, status, polling, updates and bot state passed');
}
actions().catch(err => {console.error(err); process.exitCode = 1;});

ctx.URL = URL;
ctx.document = {
	createTextNode: text => ({nodeType:3,textContent:text}),
	createElementNS(ns, tag) {
		assert.equal(ns, 'http://www.w3.org/2000/svg');
		return {tag, children: [], setAttribute(k, v) {this[k] = v;}, appendChild(el) {this.children.push(el);}};
	}
};
const spark = hf.buildSparklineSVG('main-1-out', {channels:[{channel:'main-1-out',samples:[
	{ok:true, delay_ms:50}, {ok:true,delay_ms:65}, {ok:false,delay_ms:0}, {ok:true,delay_ms:43}
]}]});
assert.deepEqual(spark.children.map(el=>el.tag), ['polyline','circle','circle']);
assert.equal(spark.children[1].fill,'#dc2626');
ctx.localStorage = {getItem: () => '{}', setItem() {throw new Error('quota');}};
hf.recordDelayHistoryLocal([{name:'one', delay_ms:20}]);
assert.equal(hf.buildSparklineSVG('one', null).tag,'span');

const history = {channels:[{channel:'main-3-out',samples:[
	{ok:false}, {ok:false}, {ok:true,delay_ms:50}, {ok:false}, {ok:true,delay_ms:55}
]}]};
const held = hf.channelStats({x:[{ok:true},{ok:false,held:true},{ok:false}]},'x');
assert.deepEqual([held.passed,held.total,held.outages],[2,3,1]);
const charts = view('tunnels');
charts.channels = () => [{key:'a',label:'First, "NL"'},{key:'b',label:'Second'}];
charts.picked = new Set(['a']);
charts.range = 5;
charts.fine = {updated:10,t:[4,6,10],series:{a:{rx:[0,22,33],tx:[0,11,22],active:[0,1,2],new:[0,125,50],delay:[0,-1,10]}}};
const csv = charts.chartCSV().trim().split('\r\n');
assert.equal(csv.length,3);
assert.equal(csv[1],'1970-01-01T00:00:06.000Z,"First, ""NL""",22,11,1,1.25,-1');
const stats = hf.channelStats(history,'main-3-out');
assert.deepEqual([stats.passed,stats.total,stats.outages,stats.percent], [2,5,2,40]);
assert.equal(hf.channelStats(history,'absent'),null);
assert.equal(hf.channelStats({x:[{d:3}]},'x'),null);
for (const n of [10,50,200]) {
	const svg = hf.buildSparklineSVG('x',{x:Array.from({length:n},(_,i)=>({ok:true,delay_ms:i+1}))});
	assert.equal(svg.children[0].points.split(' ').length, n);
}
const strict = {name:'strict',channels:[{id:'spare',tag:'x',name:'backup'}],
	lists:[{key:'work',channel:'first'}],bindings:[{name:'binding',channel:'first',lists:['work'],via:'pool',current:'x',on_down:'tunnel'}]};
assert.match(services.nowText(strict,strict.lists[0]).children,/backup/);
strict.bindings[0].via='block';
assert.match(services.nowText(strict,strict.lists[0]).children,/Нет доступных/);
const state = services.stateFor(strict);
state.lists.work = 'spare';
services.writeRoutes(strict);
assert.equal(cfg.lr_strict_work.on_down,'tunnel');
const panels=hf.buildFailoverPanels({...status,controller:[{section:'main',last_switch_at:new Date().toISOString(),last_switch_reason:'urltest faster'}]},'main');
assert.match(JSON.stringify(panels),/ниже задержка/);
const idlePanel = paused => JSON.stringify(hf.buildFailoverPanels({...status,failover:{
	section:'main',check_interval:'30s',idle_threshold_kbps:50,idle_timeout:'5m',urltest_paused:paused
}},'main'));
assert.match(idlePanel(true), /Приостановлены/);
assert.match(idlePanel(true), /Ниже 50 КБ\/с в течение 5m/);
assert.match(idlePanel(false), /каждые 30s/);
assert.doesNotMatch(idlePanel(false), /Приостановлены/);

// Exercise the actual update panel, including the Markdown used in v1.8.0.
{
	const update = view('update');
	const renderNotes = notes => {
		update._status = {installed:'1.8.0',check:{latest:'1.8.0',notes}};
		return update.renderInfo().children.at(-1).children.at(-1);
	};
	const content = node => node.nodeType === 3 ? node.textContent : Array.from(node.children, content).join('');
	const body = renderNotes([
		'### Что ещё изменилось', '', 'В **Обзоре** нажмите *Проверить*.', '',
		'- Первый пункт', '  в две строки', '- Второй пункт', '',
		'[Как настроить](https://example.org/guide_(en)) · [Установка](https://example.org/install)',
		'', '2. Запустите `test`', '3. Готово', '', '```sh', '  echo **literal**', '```'
	].join('\r\n'));
	assert.equal(body.attrs.class,'hf-notes');
	assert.deepEqual(Array.from(body.children, x => x.tag), ['h4','p','ul','p','ol','pre']);
	const [heading, paragraph, list, links, ordered, code] = body.children;
	assert.equal(content(heading),'Что ещё изменилось');
	assert.equal(paragraph.children[1].tag,'strong');
	assert.equal(paragraph.children[3].tag,'em');
	assert.equal(content(paragraph),'В Обзоре нажмите Проверить.');
	assert.deepEqual(Array.from(list.children, content), ['Первый пункт в две строки','Второй пункт']);
	assert.equal(content(links),'Как настроить · Установка');
	assert.equal(links.children[0].attrs.href,'https://example.org/guide_(en)');
	assert.equal(links.children[0].attrs.rel,'noopener noreferrer');
	assert.equal(ordered.attrs.start,'2');
	assert.equal(ordered.children[0].children[1].tag,'code');
	assert.equal(content(code),'  echo **literal**');
	const plain = renderNotes('<b>text</b> [one](data:text/plain,hello) [two](javascript:void(0)) [three](//example.org)');
	assert.equal(content(plain),'<b>text</b> one two three');
	assert.ok(plain.children[0].children.every(node => node.nodeType === 3));
	assert.equal(content(renderNotes('1.8.0 **незаконченный текст')), '1.8.0 **незаконченный текст');
}
