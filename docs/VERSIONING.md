# HearMeOut — App Versioning

Two numbers, two owners. Keep them straight and releases stay clean.

## 1. Human-facing version (you bump this) — `version` in `apps/mobile/app.config.ts`
Semantic versioning `MAJOR.MINOR.PATCH`, currently **`1.0.0`**. This is what users see on the store.
- **PATCH** (`1.0.1`): bug fixes, small tweaks.
- **MINOR** (`1.1.0`): new features, backwards-compatible.
- **MAJOR** (`2.0.0`): big or breaking changes.
Bump it by editing `version` in `app.config.ts` before a release build.

## 2. Build number (EAS bumps this automatically) — Android `versionCode` / iOS `buildNumber`
- `eas.json` has `"appVersionSource": "remote"` and `"autoIncrement": true` on the `production`
  profile. So **EAS stores and auto-increments the build number on Expo's servers every production
  build.** You never edit it by hand. Google Play requires each uploaded bundle to have a higher
  `versionCode` than the last; remote auto-increment guarantees that.
- The `versionCode: 1` in `app.config.ts` is only a local fallback; the remote source wins.

## Release flow
1. Edit `version` in `app.config.ts` if this release changes the user-facing version.
2. Commit + tag: `git tag v1.0.1 && git push --tags` (the tag triggers the mobile-build workflow),
   or run `eas build -p android --profile production` manually.
3. EAS auto-increments the build number, produces the signed `.aab`.
4. Upload/submit to Google Play (see `docs/PLAYSTORE_PUBLISH_BRIEF.md`).

## Backend / website versioning
- Backend and website ship from `main`; their "version" is the Git commit. Deploys are pull-based
  (see `.github/workflows/deploy-backend.yml` and `deploy-website.yml`).
