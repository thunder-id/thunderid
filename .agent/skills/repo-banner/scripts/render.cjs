// Renders the banners listed in a repository's .github/banners.json to
// .github/assets/banners/*.png.
//
//   node render.cjs [--repo <dir>] [--html <dir>] [<banner name> ...]
//
// --repo is the repository to render for. It defaults to the Git repository that contains
// the current directory. With no names it renders every banner. --html writes the banner
// pages to <dir> as well, for previewing in a browser. Needs the playwright and
// @fontsource packages, so run it through render.sh, which supplies them.

const fs = require('node:fs');
const path = require('node:path');
const {execFileSync} = require('node:child_process');

const skillDir = path.resolve(__dirname, '..');
const read = (...p) => fs.readFileSync(path.join(skillDir, ...p), 'utf8');

const MAX_ORBIT = 8;
const ORBIT_RADIUS = 140;

// The font files come from the @fontsource packages, so no binary is committed here.
const FONTS = [
  {family: 'Plus Jakarta Sans', weight: 700, pkg: '@fontsource/plus-jakarta-sans', file: 'plus-jakarta-sans-latin-700-normal.woff2'},
  {family: 'Inter', weight: 400, pkg: '@fontsource/inter', file: 'inter-latin-400-normal.woff2'},
  {family: 'JetBrains Mono', weight: 500, pkg: '@fontsource/jetbrains-mono', file: 'jetbrains-mono-latin-500-normal.woff2'},
];

const fontFaces = () =>
  FONTS.map(f => {
    const file = path.join(path.dirname(require.resolve(`${f.pkg}/package.json`)), 'files', f.file);
    const data = fs.readFileSync(file).toString('base64');
    return `@font-face { font-family: '${f.family}'; font-weight: ${f.weight}; src: url(data:font/woff2;base64,${data}) format('woff2'); }`;
  }).join('\n');

const logos = JSON.parse(read('assets/logos/logos.json'));
logos.thunderid = {file: '../thunderid-mark.svg', glow: '54,136,255'};

// Returns the logo's SVG, resized so that its longest side is `size` pixels.
const logoSvg = (key, size, banner) => {
  const logo = logos[key];
  if (!logo) throw new Error(`${banner}: unknown logo "${key}". Add it to assets/logos/logos.json.`);
  if (logo.file.endsWith('.png')) {
    const data = fs.readFileSync(path.join(skillDir, 'assets/logos', logo.file)).toString('base64');
    return `<img src="data:image/png;base64,${data}" width="${size}" height="${size}" alt="">`;
  }
  const svg = read('assets/logos', logo.file).trim();
  const head = svg.slice(0, svg.indexOf('>') + 1);
  const width = Number(/\bwidth="([\d.]+)"/.exec(head)?.[1]);
  const height = Number(/\bheight="([\d.]+)"/.exec(head)?.[1]);
  if (!width || !height) throw new Error(`${logo.file}: the <svg> element needs a width and a height.`);
  const scale = size / Math.max(width, height);
  const sized = head
    .replace(/\bwidth="[\d.]+"/, `width="${(width * scale).toFixed(1)}"`)
    .replace(/\bheight="[\d.]+"/, `height="${(height * scale).toFixed(1)}"`);
  return sized + svg.slice(head.length);
};

const title = text => text.replace(/<accent>(.*?)<\/accent>/g, '<span class="accent">$1</span>');

const light = key => (logos[key]?.light ? ' light' : '');

const bannerHtml = b => {
  const orbit = b.orbit ?? [];
  if (orbit.length > MAX_ORBIT) throw new Error(`${b.name}: at most ${MAX_ORBIT} logos fit on the ring.`);
  const mark = read('assets/thunderid-mark.svg').trim();
  const orbitHtml = orbit
    .map((key, i) => {
      const angle = (-90 + (i * 360) / orbit.length) * (Math.PI / 180);
      const x = (ORBIT_RADIUS * Math.cos(angle)).toFixed(1);
      const y = (ORBIT_RADIUS * Math.sin(angle)).toFixed(1);
      return `<div class="orbit${light(key)}" style="--x:${x}px;--y:${y}px;">${logoSvg(key, 24, b.name)}</div>`;
    })
    .join('\n      ');
  return `
  <div class="banner">
    <div class="lines"></div>
    <div class="body">
      <div class="copy">
        <div class="lockup">${mark.replace(/width="\d+" height="\d+"/, 'width="23" height="28"')}<span>ThunderID</span></div>
        <div class="text">
          <div class="eyebrow">${b.eyebrow}</div>
          <h1 class="title">${title(b.title)}</h1>
          <p class="desc">${b.desc}</p>
        </div>
      </div>
      <div class="art${orbit.length ? ' has-orbit' : ''}">
        <div class="ring ring-outer"></div>
        <div class="ring ring-inner"></div>
        <div class="glow" style="--glow:${logos[b.logo]?.glow ?? '54,136,255'};"></div>
        ${orbitHtml}
        <div class="tile${light(b.logo)}">${logoSvg(b.logo, orbit.length ? 84 : 104, b.name)}</div>
      </div>
    </div>
  </div>`;
};

const page = body => `<!doctype html>
<html><head><meta charset="utf-8"><style>${fontFaces()}
${read('template/banner.css')}</style></head><body>${body}</body></html>`;

const fileFor = b => b.file ?? `${path.basename(b.name)}.png`;

async function main() {
  const args = process.argv.slice(2);
  const option = flag => {
    const at = args.indexOf(flag);
    return at === -1 ? undefined : args.splice(at, 2)[1];
  };
  const htmlDir = option('--html');
  const repoRoot = path.resolve(
    option('--repo') ||
      process.env.BANNER_REPO ||
      execFileSync('git', ['rev-parse', '--show-toplevel'], {encoding: 'utf8'}).trim(),
  );

  const configPath = path.join(repoRoot, '.github/banners.json');
  if (!fs.existsSync(configPath)) throw new Error(`No banner config at ${configPath}`);
  const {banners} = JSON.parse(fs.readFileSync(configPath, 'utf8'));
  for (const b of banners) {
    for (const key of ['name', 'eyebrow', 'title', 'desc', 'logo']) {
      if (!b[key]) throw new Error(`${b.name ?? 'A banner'} has no "${key}" in ${configPath}`);
    }
  }

  const unknown = args.filter(a => !banners.some(b => b.name === a));
  if (unknown.length) throw new Error(`No banner named: ${unknown.join(', ')}`);
  const targets = args.length ? banners.filter(b => args.includes(b.name)) : banners;

  const outDir = path.join(repoRoot, '.github/assets/banners');
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  const context = await browser.newContext({viewport: {width: 1000, height: 420}, deviceScaleFactor: 2});
  const tab = await context.newPage();
  fs.mkdirSync(outDir, {recursive: true});
  if (htmlDir) fs.mkdirSync(htmlDir, {recursive: true});

  for (const b of targets) {
    const html = page(bannerHtml(b));
    await tab.setContent(html, {waitUntil: 'load'});
    await tab.evaluate(() => document.fonts.ready);
    const out = path.join(outDir, fileFor(b));
    await tab.locator('.banner').screenshot({path: out, omitBackground: true});
    if (htmlDir) fs.writeFileSync(path.join(htmlDir, fileFor(b).replace(/\.png$/, '.html')), html);
    console.log(path.relative(repoRoot, out));
  }
  await browser.close();
}

main().catch(err => {
  console.error(err.message);
  process.exit(1);
});
