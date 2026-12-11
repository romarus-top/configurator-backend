import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const REPO_ROOT = path.resolve(fileURLToPath(new URL('../..', import.meta.url)));

function nextValue(argv, index, flag) {
  const value = argv[index + 1];
  if (value === undefined || value.startsWith('--')) {
    throw new Error(`Missing value for ${flag}`);
  }
  return value;
}

export function parseCliArgs(argv = process.argv.slice(2)) {
  const opts = {
    scenario: 'all',
    target: 'stand',
    baseUrl: 'http://127.0.0.1:8000',
    backendUrl: 'http://127.0.0.1:18081',
    fakeControlUrl: 'http://127.0.0.1:21110',
    pause: false,
    slowMo: 350,
    headless: false,
    recordDir: null,
    manageStand: false,
    list: false,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    switch (arg) {
      case '--scenario':
        opts.scenario = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--target':
        opts.target = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--base-url':
        opts.baseUrl = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--backend-url':
        opts.backendUrl = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--fake-control-url':
        opts.fakeControlUrl = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--slow-mo': {
        const raw = nextValue(argv, i, arg);
        const parsed = Number(raw);
        if (!Number.isFinite(parsed) || parsed < 0) {
          throw new Error(`Invalid --slow-mo value: ${raw}`);
        }
        opts.slowMo = parsed;
        i += 1;
        break;
      }
      case '--record':
        opts.recordDir = nextValue(argv, i, arg);
        i += 1;
        break;
      case '--pause':
        opts.pause = true;
        break;
      case '--headless':
        opts.headless = true;
        break;
      case '--manage-stand':
        opts.manageStand = true;
        break;
      case '--list':
        opts.list = true;
        break;
      default:
        throw new Error(`Unknown CLI argument: ${arg}`);
    }
  }

  if (opts.target !== 'stand' && opts.target !== 'fake') {
    throw new Error(`Unsupported --target "${opts.target}": expected "stand" or "fake"`);
  }

  return opts;
}

const PROFILES = {
  stand: {
    target: 'stand',
    domainName: 'Центральный',
    primaryCamera: 'Главный вход',
    liveCamera: 'Камера 2',
    bulkCameras: ['Камера 2', 'Камера 3'],
    bulkFolderPath: ['Папка B'],
    bulkFolderTarget: 'Папка B',
    deleteCamera: 'Камера 4',
    ptzCamera: 'Камера 6 (TestDevice)',
    primaryServer: 'Node1',
    primaryStorage: 'Archive AliceBlue',
    parentFolderForNewSubfolder: 'Папка A',
    moveFolderSource: 'Папка C',
    moveFolderTarget: 'Папка A',
    searchQueries: [
      { query: 'Virtual', minResults: 1 },
      { query: 'Камера 5', minResults: 1 },
      { query: '127.0', minResults: 1 },
    ],
    wizardServer: 'Node1',
    wizardVendor: 'Virtual',
    wizardModel: 'TestDevice',
    exportCameras: ['Главный вход'],
    supportsActAs: false,
    supportsFolderRootMove: false,
    supportsFolderMoveUndo: false,
    supportsDiscoveryStop: false,
    supportsOfflineServerFilter: false,
    skipOnStand: {
      actAs: true,
      folderRootMove: true,
      folderMoveUndo: true,
      discoveryStop: true,
      offlineServerFilter: true,
    },
  },
  fake: {
    target: 'fake',
    domainName: 'Домен 1',
    primaryCamera: 'Главный вход',
    liveCamera: 'Главный вход',
    bulkCameras: ['Главный вход', 'Ангар — ворота'],
    bulkFolderPath: ['Домен 1', 'Входные группы'],
    bulkFolderTarget: 'Столовая',
    deleteCamera: 'Выезд',
    ptzCamera: 'Главный вход',
    primaryServer: 'Сервер — Офис',
    primaryStorage: 'Хранилище — Офис',
    parentFolderForNewSubfolder: 'Офис на Тверской',
    moveFolderSource: 'Главное здание',
    moveFolderTarget: 'Цех',
    searchQueries: [
      { query: 'Hik', minResults: 1 },
      { query: '192.168', minResults: 1 },
      { query: 'Склад', minResults: 1 },
    ],
    wizardServer: 'Сервер — Офис',
    wizardVendor: 'Axis',
    wizardModel: 'P3245-LV',
    exportCameras: ['Главный вход', 'Ангар — ворота'],
    supportsActAs: true,
    supportsFolderRootMove: false,
    supportsFolderMoveUndo: true,
    supportsDiscoveryStop: true,
    supportsOfflineServerFilter: true,
    skipOnStand: {
      actAs: false,
      folderRootMove: true,
      folderMoveUndo: false,
      discoveryStop: false,
      offlineServerFilter: false,
    },
  },
};

export function getProfile(target) {
  const profile = PROFILES[target];
  if (!profile) {
    throw new Error(`Unsupported target "${target}": expected "stand" or "fake"`);
  }
  return profile;
}
