// Check the same UTF-8 hashes LuCI looks up in the packaged LMO index.
// No npm dependencies: this also runs before the release packages are built.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

function hash(key) {
	// SuperFastHash, including the signed byte in the 1- and 3-byte tails.
	const b = Buffer.from(key);
	let h = b.length, i = 0;
	for (; i + 4 <= b.length; i += 4) {
		h += b.readUInt16LE(i);
		h = (h << 16) ^ h ^ (b.readUInt16LE(i + 2) << 11);
		h += h >>> 11;
	}
	switch (b.length - i) {
	case 3:
		h += b.readUInt16LE(i);
		h ^= (h << 16) ^ (b.readInt8(i + 2) << 18);
		h += h >>> 11;
		break;
	case 2:
		h += b.readUInt16LE(i);
		h ^= h << 11;
		h += h >>> 17;
		break;
	case 1:
		h += b.readInt8(i);
		h ^= h << 10;
		h += h >>> 1;
	}
	h ^= h << 3;
	h += h >>> 5;
	h ^= h << 4;
	h += h >>> 17;
	h ^= h << 25;
	return (h + (h >>> 6)) >>> 0;
}

function catalog(file) {
	const entries = new Map();
	// These catalogs use singular msgid/msgstr pairs with optional continuations.
	const decode = field => field.trim().split(/\r?\n/).map(s => JSON.parse(s)).join('');
	for (const block of fs.readFileSync(file, 'utf8').split(/\r?\n\s*\r?\n/)) {
		if (!block.trim()) continue;
		const parts = block.replace(/^#.*$/gm, '').trim().split(/^msgstr /m);
		assert.equal(parts.length, 2, file + ': ' + block);
		const key = decode(parts[0].replace(/^msgid /, ''));
		if (!key) continue;
		assert(!entries.has(key), file + ': duplicate ' + key);
		entries.set(key, decode(parts[1]));
	}
	return entries;
}

function compiled(file) {
	const b = fs.readFileSync(file);
	const entries = new Map();
	const start = b.readUInt32BE(b.length - 4);
	assert.equal((b.length - 4 - start) % 16, 0, file);
	let prev = -1;
	for (let i = start; i < b.length - 4; i += 16) {
		const id = b.readUInt32BE(i), off = b.readUInt32BE(i + 8), size = b.readUInt32BE(i + 12);
		assert(id > prev && off + size <= start, file + ': invalid index');
		entries.set(id, b.toString('utf8', off, off + size));
		prev = id;
	}
	return entries;
}

function sources(dir, keys) {
	for (const item of fs.readdirSync(dir, { withFileTypes: true })) {
		const file = path.join(dir, item.name);
		if (item.isDirectory()) sources(file, keys);
		else if (file.endsWith('.json') && path.basename(dir) === 'menu.d') {
			for (const entry of Object.values(JSON.parse(fs.readFileSync(file, 'utf8'))))
				if (entry.title) keys.add(entry.title);
		} else if (file.endsWith('.js')) {
			const js = fs.readFileSync(file, 'utf8');
			// LuCI strips edge spaces and collapses whitespace before hashing.
			const calls = js.matchAll(/\b_\(\s*(['"])((?:\\.|(?!\1).)*)\1\s*\)/g);
			let count = 0;
			for (const [, , raw] of calls) {
				const key = raw.replace(/\\(['"\\])/g, '$1');
				assert.equal(key, key.trim().replace(/[ \t\n]+/g, ' '), file + ': ' + key);
				keys.add(key);
				count++;
			}
			assert.equal(count, (js.match(/\b_\(/g) || []).length, file + ': use literal translation keys');
		}
	}
}

// Regression for the mixed-language overview. Use a neutral label first,
// then check that Cyrillic supplied by a subscription survives verbatim.
function overview(dir, lmo) {
	const vm = require('node:vm');
	const context = vm.createContext({
		_: s => lmo.get(hash(s.trim().replace(/[ \t\n]+/g, ' '))) || s,
		view: { extend: x => x }, baseclass: { extend: x => x },
		rpc: { declare: () => () => {} },
		E: (tag, attrs, children = []) => ({ children, appendChild(n) { children.push(n); } })
	});
	vm.runInContext(`String.prototype.format = function(...args) {
		return this.replace(/%[sd]/g, () => args.shift());
	}`, context);
	function load(file) {
		const source = fs.readFileSync(path.join(dir, 'root/www/luci-static/resources', file), 'utf8');
		return vm.runInContext('(function(){' + source + '\n})()', context);
	}
	const ui = context.hfui = load('hybrid-failover/hf-ui.js');
	const dashboard = load('view/hybrid-failover/dashboard.js');
	const tag = 'glob-1-out';
	const data = dashboard._lastStatus = {
		engine_mode: 'native', engine_running: true, nft_ok: true, fakeip_ok: true,
		failover: { section: 'glob', policy: 'fastest' },
		controller: [{ section: 'glob', active: tag, mode: 'urltest' }],
		channels: [{ name: tag, type: 'vless', available: true, delay_ms: 65 }]
	};
	dashboard._lastRefreshTime = '11:29:23 PM';
	ui.setChannelNames({ [tag]: 'EU 1' });
	const output = JSON.stringify([dashboard.headerPills(), ui.buildStatusHero(data),
		ui.buildMetricCards(data), ui.buildChannelsOverview(data.channels, data, true),
		ui.buildStatusHero({ ...data, section_disabled: true }),
		ui.buildStatusHero({ ...data, dont_touch_dhcp: true }),
		ui.parseChecklist({ ok: true, report: { ...data, dont_touch_dhcp: true } }),
		ui.statusMessage('handshake устарел (2m)')]);
	assert.doesNotMatch(output, /[а-яё]|%[sd]/i);
	assert(output.includes('EU 1') && output.includes(dashboard._lastRefreshTime));
	const manual = { ...data, dont_touch_dhcp: true };
	assert.match(JSON.stringify(ui.buildStatusHero(manual)), /dnsmasq/);
	assert.doesNotMatch(JSON.stringify(ui.buildStatusHero(data)), /dnsmasq/);
	assert.match(JSON.stringify(ui.parseChecklist({ ok: true, report: manual })), /dnsmasq/);
	const failed = ui.parseChecklist({ ok: false, data: { ok: false, error: 'dns timeout' } });
	assert.equal(failed[0].text, 'dns timeout');
	assert.equal(failed[0].ok, false);
	assert.equal(ui.overallState({ ...manual, fakeip_ok: false }), 'degraded');
	assert(ui.parseChecklist({ ...manual, fakeip_ok: false }).some(check => !check.ok));
	ui.setChannelNames({ [tag]: '🇪🇺 Автовыбор' });
	assert(JSON.stringify(dashboard.headerPills()).includes('🇪🇺 Автовыбор'));
}

const formats = s => s.match(/%[ds%]/g) || [];
for (const [project, name] of [['luci', 'hybrid-failover'], ['luci-curfew', 'curfew']]) {
	const dir = path.join(__dirname, '..', project);
	const keys = new Set();
	sources(path.join(dir, 'root'), keys);
	for (const lang of ['en', 'zh-cn']) {
		const po = catalog(path.join(dir, 'po', lang, name + '.po'));
		const lmo = compiled(path.join(dir, 'i18n', name + '.' + lang + '.lmo'));
		for (const key of keys) {
			const value = po.get(key), label = name + '.' + lang + ': ' + key;
			assert(value && value.trim() && !/[а-яё]/i.test(value), 'Missing translation: ' + label);
			assert.deepEqual(formats(value), formats(key), 'Format mismatch: ' + label);
			assert.equal(lmo.get(hash(key)) ?? key, value, 'Recompile translations: ' + label);
		}
		if (project === 'luci') overview(dir, lmo);
		console.log(name + '.' + lang + ': ' + keys.size + ' LuCI strings verified');
	}
}
