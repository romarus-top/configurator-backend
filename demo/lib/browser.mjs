import fs from 'node:fs';
import path from 'node:path';

export function buildBrowserLaunchOptions(opts = {}) {
  return {
    channel: 'chrome',
    headless: Boolean(opts.headless),
    slowMo: opts.slowMo ?? 350,
  };
}

export function buildContextOptions(opts = {}, scenarioId = 'tour') {
  const viewport = { width: 1440, height: 900 };
  const contextOpts = { viewport };

  if (opts.recordDir) {
    const dir = path.resolve(opts.recordDir, String(scenarioId));
    contextOpts.recordVideo = {
      dir,
      size: viewport,
    };
  }

  return contextOpts;
}

export async function launchDemoBrowser(opts = {}, scenarioId = 'tour') {
  const { chromium } = await import('playwright');
  const launchOpts = buildBrowserLaunchOptions(opts);
  const contextOpts = buildContextOptions(opts, scenarioId);

  if (contextOpts.recordVideo?.dir) {
    fs.mkdirSync(contextOpts.recordVideo.dir, { recursive: true });
  }

  const browser = await chromium.launch(launchOpts);
  const context = await browser.newContext(contextOpts);
  const page = await context.newPage();

  const close = async () => {
    const videos = [];
    for (const p of context.pages()) {
      const video = p.video();
      if (video) {
        videos.push(video);
      }
    }
    await context.close();
    const videoPaths = [];
    for (const v of videos) {
      try {
        const vp = await v.path();
        if (vp) {
          videoPaths.push(vp);
        }
      } catch {
        // video might not be available if page closed before first frame
      }
    }
    await browser.close();
    return videoPaths;
  };

  return { browser, context, page, close };
}
