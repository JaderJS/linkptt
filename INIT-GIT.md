# Initialize Git

Run these commands from the repository root after extracting this scaffold:

```bash
git init -b main
git add .
git diff --cached --check
git status
git commit -m "chore(repo): bootstrap PTT monorepo"
```

If Git has no author configured yet:

```bash
git config --global user.name "Your Name"
git config --global user.email "you@example.com"
```

Connect the remote repository after creating it on your Git host:

```bash
git remote add origin <REMOTE_URL>
git push -u origin main
```

Before the first commit, decide the canonical Go module path and replace the placeholder:

```bash
go mod edit -module=github.com/<organization-or-user>/ptt
go mod tidy
```

Do not commit credentials, `.env` files, audio recordings or generated binaries.
