const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const source = fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/routing.js', 'utf8');
const context = {
 L: { toArray: v => Array.isArray(v) ? v : v == null ? [] : [v] },
 _: s => s, Event,
 dom: { bindClassInstance() {} },
 ui: { AbstractElement: { extend(methods) {
  function Widget(...args) { methods.__init__.apply(this, args); }
  Widget.prototype = { setUpdateEvents() {}, setChangeEvents() {}, ...methods };
  return Widget;
 } } },
 E(tag, attrs, children) {
  const node = new EventTarget();
  node.attrs = { ...attrs }; node.children = children;
  node.setAttribute = (k, v) => { node.attrs[k] = v; };
  node.classList = { toggle(k, on) { node.attrs[k] = on; } };
  return node;
 }
};
vm.createContext(context);
vm.runInContext("String.prototype.format = function(n) { return this.replace('%d', n); };", context);
vm.runInContext(source.slice(source.indexOf('var ChipsWidget ='), source.indexOf('var CBIChips =')), context);
const stored = ['youtube'];
const widget = new context.ChipsWidget(stored, { youtube: 'YouTube', telegram: 'Telegram' }, {});
widget.render();
assert.equal(widget.countEl.textContent, 'Выбрано: 1');
const click = key => widget.chips[key].attrs.click({ preventDefault() {} });
click('telegram');
assert.deepEqual(stored, ['youtube'], 'click must not mutate LuCI cfgvalue or saving skips the write');
assert.deepEqual(Array.from(widget.getValue()), ['youtube', 'telegram']);
const saved = widget.getValue();
const reopened = new context.ChipsWidget(saved, { youtube: 'YouTube', telegram: 'Telegram' }, {});
reopened.render();
assert.equal(reopened.chips.telegram.attrs['aria-pressed'], 'true');
click('youtube'); click('telegram');
assert.equal(widget.getValue().length, 0, 'removing all lists must save an empty selection');
const reset = ['telegram'];
widget.setValue(reset);
assert.equal(widget.chips.youtube.attrs['aria-pressed'], 'false');
assert.equal(widget.chips.telegram.attrs['aria-pressed'], 'true');
click('telegram');
assert.deepEqual(reset, ['telegram'], 'setValue must also detach the saved array');
console.log('routing widgets: selection, clearing, reopening and setValue passed');

// The first two links use the same account, so ListRoutes omits the second.
context.parseLink = () => ({ scheme: 'vless', host: '192.0.2.1', port: '443' });
vm.runInContext(source.slice(source.indexOf('function defaultChannelName('), source.indexOf('var ChipsWidget =')), context);
const routes = context.channelRoutes({ name: 'glob', channels: [
 { primary: true, name: 'VPN' },
 { index: 1, tag: 'glob-1-out', name: 'First' },
 { index: 3, name: 'Third' }
] });
const links = ['one', 'two', 'three'];
const live = [1, 2, 3].map(n => ({ name: 'glob-' + n + '-out', delay_ms: n * 10, display: '192.0.2.1:443' }));
const list = new context.ChannelListWidget(links, { section: 'glob', routes, live });
assert.equal(list.nameByLink.one, 'First');
assert.equal(list.nameByLink.two, undefined);
assert.equal(list.nameByLink.three, 'Third');
assert.equal(list.liveByLink.two.delay_ms, 20);
assert.equal(list.liveByLink.three.delay_ms, 30);
const stale = new context.ChannelListWidget(links, { section: 'glob', routes, live: [live[0], live[2]] });
assert.equal(stale.liveByLink.two, undefined, 'missing probe must not use a neighbour on the same host');
assert.equal(context.channelRoutes({ channels: [{ tag: 'glob-3-out', name: 'Third' }] })[2].name, 'Third');
console.log('routing widgets: per-link names and delays preserved');

const uiSource = fs.readFileSync('luci/root/www/luci-static/resources/hybrid-failover/hf-ui.js', 'utf8');
const dashboard = fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/dashboard.js', 'utf8');
vm.runInContext("String.prototype.format = function(...args) { return this.replace(/%[sd]/g, () => args.shift()); };", context);
context.unwrapData = r => r.data;
context.protoLabel = () => 'VLESS';
vm.runInContext(uiSource.slice(uiSource.indexOf('function subscriptionLabel('), uiSource.indexOf('// Splits a channel name')), context);
context.hfui = { subscriptionLabel: context.subscriptionLabel, sourceLabel: context.sourceLabel, pill: (text, state) => ({text, state}) };
vm.runInContext(dashboard.slice(dashboard.indexOf('function subscriptionWarnings('), dashboard.indexOf('function exportHistoryFile(')), context);
const section = {name: 'glob', channels: [{name: 'First', tag: 'glob-1-out', index: 1}, {name: 'Manual', tag: 'glob-3-out', index: 3}],
 link_sources: {1: [{number: 1, title: 'Alpha'}, {number: 2, title: 'Beta'}], 2: [{number: 2, title: 'Beta'}]}};
const marked = new context.ChannelListWidget(links, { section: 'glob', routes: context.channelRoutes(section), live });
assert.match(marked.sourceByLink.one, /№1 · Alpha .*№2 · Beta/);
assert.equal(marked.sourceByLink.two, 'Подписка №2 · Beta');
assert.equal(marked.sourceByLink.three, undefined);
const names = context.channelNamesFrom({data: {sections: [section]}});
assert.match(context.channelTitle(live[0], names), /First .*Alpha .*Beta/);
assert.match(context.channelTitle(live[1], names), /192\.0\.2\.1.*Beta/);
assert.equal(context.channelTitle(live[2], names), 'Manual');
const now = 1800000000;
const status = {configured: 6, refreshed: true, sources: [
 {title: 'Alpha', expire: now + 7*86400}, {expire: now}, {expire: now+7*86400+1},
 {expire: 0}, {expire: 'broken'}, {expire: now - 1}
]};
const warnings = context.subscriptionWarnings(status, now*1000);
assert.deepEqual(Array.from(warnings, w => w.state), ['warn', 'bad', 'bad']);
assert.match(warnings[0].text, /№1 · Alpha заканчивается/);
assert.match(warnings[1].text, /№2 закончилась/);
for (const empty of [null, { ...status, stale: true }, { ...status, configured: 0 }, { ...status, refreshed: false }, { ...status, sources: [] }])
 assert.equal(context.subscriptionWarnings(empty, now*1000).length, 0);
console.log('subscription sources, alternate transports, expiry boundary and missing dates passed');
