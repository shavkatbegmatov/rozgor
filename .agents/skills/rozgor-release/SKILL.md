---
name: rozgor-release
description: >-
  Use this skill whenever an implementation, bug fix, or UI change in Roʻzgʻor is
  finished and ready to be verified locally, committed, pushed, merged via PR, and
  automatically deployed to production.
---

# Roʻzgʻor — Avtomatik tekshiruv, PR va Prod Deploy

Ish yakunlanib, barcha mahalliy oʻzgarishlar tayyor boʻlgach, foydalanuvchidan qayta
soʻramasdan quyidagi tartibni ketma-ket bajaring.

## 1. Mahalliy tekshiruvlar (hammasi yashil boʻlishi shart)

1. Ishlayotgan tarmoq `master` emasligini tekshiring (`git branch --show-current`).
2. `rozgor-api` (PostgreSQL `5439` portda ishlayotganini tekshirib, `5432`/`5433` ga
   tegmasdan):
   ```powershell
   $env:PATH = "C:\Program Files\Git\usr\bin;$env:PATH"
   $env:CI = 'true'
   cd d:\Projects\ROZGOR\rozgor\rozgor-api
   go vet ./...; if ($LASTEXITCODE -eq 0) { go test -p 1 ./... }
   ```
3. `rozgor-web`:
   ```powershell
   cd d:\Projects\ROZGOR\rozgor\rozgor-web
   npm run typecheck; if ($LASTEXITCODE -eq 0) { npm run lint }; if ($LASTEXITCODE -eq 0) { npm test }; if ($LASTEXITCODE -eq 0) { npm run build }
   ```
   Build natijasida `Initial JS (gzip)` <= `150.0 KB` ekanini tasdiqlang.

## 2. Git holatini tekshirish, commit va push

1. `git status -s` natijasini koʻzdan kechiring:
   - Haqiqiy bank eksportlari, `.csv`/`.xlsx` koʻchirmalar, SMS/xabar namunalari yoki
     vaqtinchalik fayllar yoʻqligiga ishonch hosil qiling (hech qachon repoga kirmaydi).
2. `git add -A`, aniq mazmunli xabar bilan `git commit`, soʻng `git push -u origin HEAD`
   bajaring.

## 3. PR, yashil CI va `master`ga deploy

1. PR oching:
   `gh pr create --base master --head <branch> --title "..." --body "..."`
2. PR tekshiruvlarini oxirigacha kuting:
   `gh pr checks <pr> --watch` (xato boʻlsa toʻxtang va sababini tuzating).
3. Hammasi yashil boʻlgach **Squash and merge** qiling:
   `gh pr merge <pr> --squash --delete-branch`
4. Lokal `master`ni yangilang va `master` CI/CD deploy runʼini kuting:
   ```powershell
   git switch master; git pull
   $sha = git rev-parse --short HEAD
   gh run list --branch master -L 3
   gh run watch <run-id> --exit-status
   ```

## 4. Tashqi prod tekshiruvi va hujjatlar

1. Coolify konteyner almashguncha (~20–40 s) `https://rozgor.noesis.uz/healthz` ga
   soʻrov yuboring (`HTTP 200` va `version` ichida `$sha` chiqishini tasdiqlang).
2. Yangi yoki oʻzgargan API yoʻli kirmasdan `401`, mavjud boʻlmagan yoʻl `404`
   berishini tekshiring.
3. Faqat `.md` hujjatlar ([docs/HOLAT.md](docs/HOLAT.md), kerak boʻlsa
   [CLAUDE.md](CLAUDE.md)) ni yangilang (`paths-ignore: "**.md"` sababli qayta deploy
   yurmaydi) va `master`ga commit/push qiling.
