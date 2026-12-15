---
sidebar_position: 5
title: Binaire Windows
---

# Installation du binaire Windows

SolidPing peut s'exécuter sur des systèmes Windows en tant qu'exécutable autonome ou en tant que service Windows.

## winget {#winget}

La méthode la plus simple, sur Windows 10 et 11 :

```powershell
winget install fclairamb.SolidPing
```

Cela place une commande `solidping` dans votre `PATH` (ouvrez d'abord un nouveau terminal), de sorte
que les exemples ci-dessous fonctionnent avec `solidping` à la place de `.\solidping.exe`.
Mettez-le à niveau plus tard avec `winget upgrade fclairamb.SolidPing`.

Pour l'installer pour tous les utilisateurs, ce qui convient à un service Windows, ajoutez
`--scope machine` depuis une invite administrateur.

## Scoop {#scoop}

```powershell
scoop bucket add fclairamb https://github.com/fclairamb/scoop-bucket
scoop install solidping
```

Mettez-le à niveau plus tard avec `scoop update solidping`.

## Chocolatey {#chocolatey}

```powershell
choco install solidping
```

Depuis une invite administrateur. Mettez-le à niveau plus tard avec `choco upgrade solidping`.
Le [paquet](https://community.chocolatey.org/packages/solidping) télécharge la
version officielle et la vérifie par rapport au checksum publié. Une nouvelle version y apparaît
après la modération de Chocolatey, de sorte qu'elle peut être en retard de quelques jours sur la
publication GitHub.

## Téléchargement {#download}

Téléchargez la dernière version Windows depuis GitHub :

1. Allez sur la page des [publications SolidPing](https://github.com/fclairamb/solidping/releases)
2. Téléchargez `solidping-windows-amd64.zip`
3. Extrayez-le dans `C:\Program Files\SolidPing` — l'archive contient un unique
   `solidping.exe`, déjà nommé

Ou utilisez PowerShell, depuis une invite administrateur :

```powershell
# Download the latest release
Invoke-WebRequest -Uri "https://github.com/fclairamb/solidping/releases/latest/download/solidping-windows-amd64.zip" -OutFile "solidping-windows-amd64.zip"

# Extract it (produces C:\Program Files\SolidPing\solidping.exe)
Expand-Archive -Path "solidping-windows-amd64.zip" -DestinationPath "C:\Program Files\SolidPing"
```

Placez `solidping.exe` dans `C:\Program Files\SolidPing` (ou un autre dossier
que seuls les administrateurs peuvent écrire) si vous prévoyez de l'exécuter comme un
[service](#windows-service) : le service l'exécute en tant que `LocalSystem`, donc quiconque peut
remplacer le fichier obtient le contrôle total de la machine. Un dossier créé directement sous
`C:\`, tel que `C:\solidping`, laisse chaque utilisateur local changer ce qu'il contient, et
`solidping service install` refuse un binaire qui s'y trouve.

### Vérifier le checksum (recommandé) {#verify-the-checksum-recommended}

Chaque publication publie aussi `solidping-checksums.txt`, qui couvre les cinq
archives `.gz`/`.zip` publiées. Vérifiez-le par rapport au `.zip` téléchargé
lui-même — avant de l'extraire, de sorte que la vérification porte exactement
sur ce que GitHub a servi :

```powershell
Invoke-WebRequest -Uri "https://github.com/fclairamb/solidping/releases/latest/download/solidping-checksums.txt" -OutFile "solidping-checksums.txt"

# The checksums file lists the sha256 for each platform's archive — find the
# solidping-windows-amd64.zip line and compare it to the hash below.
Get-FileHash solidping-windows-amd64.zip -Algorithm SHA256
Get-Content solidping-checksums.txt | Select-String "solidping-windows-amd64.zip"
```

## Exécution {#running}

### Démarrage rapide avec SQLite {#quick-start-with-sqlite}

Ouvrez l'invite de commandes ou PowerShell dans le répertoire contenant `solidping.exe` :

```powershell
# Run with SQLite (data stored in current directory)
.\solidping.exe serve
```

### Avec PostgreSQL {#with-postgresql}

```powershell
# Set environment variables
$env:SP_DB_TYPE = "postgres"
$env:SP_DB_URL = "postgresql://user:password@localhost:5432/solidping"

# Run the server
.\solidping.exe serve
```

### Exécuter les migrations de base de données {#run-database-migrations}

```powershell
.\solidping.exe migrate
```

## Service Windows {#windows-service}

`solidping.exe` s'exécute comme un service Windows natif, sans wrapper tiers.
Depuis une invite PowerShell administrateur :

```powershell
# Register the service: automatic start, restarted on failure
solidping service install
```

Cela enregistre un service `SolidPing` qui démarre avec Windows et redémarre
après un échec. Il crée aussi le dossier de données `C:\ProgramData\SolidPing`,
lisible uniquement par `SYSTEM` et les Administrateurs, puisqu'il contient votre configuration
et votre base de données. Le service s'exécute en tant que `LocalSystem` depuis ce dossier, si
bien que la base de données SQLite et les logs s'y retrouvent :

```
C:\ProgramData\SolidPing\
├── config.yml        (your configuration)
├── solidping.db      (the SQLite database, if you use SQLite)
├── data\files\       (file storage)
└── logs\
    ├── solidping.log (rotated at 20 MB, 2 backups kept)
    └── crash.log     (Go runtime crash output, if any)
```

Configurez-le dans `C:\ProgramData\SolidPing\config.yml` (voir
[Fichier de configuration](#configuration-file) ci-dessous ; ouvrez-le depuis la même
invite administrateur, p. ex. `notepad C:\ProgramData\SolidPing\config.yml`),
et non avec des variables d'environnement : la clé de registre du service est lisible par chaque
utilisateur local, donc les secrets comme l'URL de la base de données ou le mot de passe SMTP ne
doivent pas y figurer.

Puis démarrez-le :

```powershell
solidping service start
```

Gérez-le :

```powershell
Get-Service SolidPing          # status
solidping service stop         # waits until it has stopped
Restart-Service SolidPing      # after a config.yml change
solidping service uninstall    # stops and removes it, keeps C:\ProgramData\SolidPing
```

`service install` accepte `--dir` pour utiliser un autre dossier de données et `--name` pour
choisir un autre nom de service (pour exécuter deux instances, par exemple). Passez le même
`--name` à `start`, `stop` et `uninstall`.

Si le dossier de données existe déjà, `service install` ne le réutilise que s'il est encore tel
qu'une installation précédente l'a laissé : un vrai dossier (ni un lien ni une jonction), appartenant
à `SYSTEM`, aux Administrateurs ou à vous, lisible uniquement par `SYSTEM` et les Administrateurs,
sans rien à l'intérieur appartenant à un autre compte ou ouvert aux autres utilisateurs. Sinon il
s'arrête avec une erreur nommant le problème. N'importe quel utilisateur local peut créer un dossier
sous `C:\ProgramData` et en garderait le contrôle : supprimez donc le dossier (après avoir sauvé ce
dont vous avez besoin) ou choisissez-en un autre avec `--dir`, puis relancez `service install`.

Le service exécute le `solidping.exe` qui l'a installé. Si vous déplacez ce fichier, relancez
`service uninstall` puis `service install`. `service install` refuse un `solidping.exe` qu'un autre
compte pourrait remplacer : le fichier et chaque dossier au-dessus doivent appartenir à `SYSTEM`,
aux Administrateurs, à `TrustedInstaller` ou à vous, et aucun ne doit permettre à un autre compte
de l'écrire (le lire et l'exécuter est acceptable, comme dans `C:\Program Files`). Il vérifie les
parents du dossier de données de la même manière, puisque quiconque peut remplacer
`C:\ProgramData\acme` peut échanger le dossier `SolidPing` qui s'y trouve contre le sien. Le service
revérifie tout cela à chaque démarrage, et si une vérification échoue, il écrit la raison dans le
journal d'événements Application et ne démarre pas.

Le mode agent fonctionne aussi comme un service : définissez `node.role: agent` dans `config.yml`
(l'équivalent de `SP_NODE_ROLE=agent` ; voir [Nœuds agents](/configuration#agent-nodes)).

### Venir de NSSM {#coming-from-nssm}

Les versions antérieures de cette page utilisaient NSSM. Pour basculer, depuis une invite
administrateur :

```powershell
nssm stop SolidPing
nssm remove SolidPing confirm
solidping service install
```

Copiez ensuite votre `config.yml` et, avec SQLite, `solidping.db` (ainsi que
`data\files\`, le cas échéant) depuis l'ancien `AppDirectory` vers
`C:\ProgramData\SolidPing`, transformez les variables d'environnement que vous aviez définies avec
`AppEnvironmentExtra` en entrées de `config.yml`, puis exécutez
`solidping service start`. Copiez plutôt que de déplacer : une copie prend les règles d'accès du
dossier de données, tandis qu'un fichier déplacé conserve celles de l'ancien dossier, qu'un
`service install` ultérieur refuserait si elles laissaient entrer d'autres utilisateurs.

## Fichier de configuration {#configuration-file}

À la place des variables d'environnement, vous pouvez utiliser un fichier de configuration. Pour le
service, créez `C:\ProgramData\SolidPing\config.yml` ; lorsque vous lancez `solidping serve` à la
main, placez-le dans le répertoire courant :

```yaml
db:
  type: postgres
  url: postgresql://user:password@localhost:5432/solidping

server:
  listen: ":4000"

email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: smtp-password
  from: noreply@example.com
```

Sans `config.yml`, il utilise SQLite et écoute sur le port 4000. Chaque variable `SP_*`
a un équivalent `config.yml`, voir le
[Guide de configuration](/configuration).

## Pare-feu {#firewall}

Autorisez les connexions entrantes à travers le pare-feu Windows :

```powershell
# Allow inbound on port 4000
New-NetFirewallRule -DisplayName "SolidPing" -Direction Inbound -Protocol TCP -LocalPort 4000 -Action Allow
```

Ou via l'interface graphique du pare-feu Windows :
1. Ouvrez « Windows Defender Firewall avec fonctions avancées de sécurité »
2. Cliquez sur « Règles de trafic entrant » → « Nouvelle règle »
3. Sélectionnez « Port » → TCP → Ports locaux spécifiques : 4000
4. Autorisez la connexion
5. Nommez-la « SolidPing »

## Reverse proxy IIS {#iis-reverse-proxy}

Si vous utilisez IIS, vous pouvez le configurer comme reverse proxy :

1. Installez les modules URL Rewrite et Application Request Routing
2. Activez le proxy dans ARR
3. Ajoutez une règle de réécriture dans `web.config` :

```xml
<?xml version="1.0" encoding="UTF-8"?>
<configuration>
    <system.webServer>
        <rewrite>
            <rules>
                <rule name="SolidPing Proxy" stopProcessing="true">
                    <match url="(.*)" />
                    <action type="Rewrite" url="http://localhost:4000/{R:1}" />
                </rule>
            </rules>
        </rewrite>
    </system.webServer>
</configuration>
```

SolidPing compresse ses propres réponses en gzip (`SP_SERVER_COMPRESSION`, défaut
`true`), donc IIS n'a pas besoin de son propre module de compression pour cela — et en activer un
malgré tout est sans danger, puisque une réponse qui porte déjà
`Content-Encoding` passe intacte.

## Logs {#logs}

Le service écrit ses logs dans `C:\ProgramData\SolidPing\logs\solidping.log`,
avec rotation à 20 Mo et conservation de deux fichiers plus anciens (`solidping.log.1`, `.2`). La
sortie de crash du runtime Go (panics), si le service est mort inopinément, va dans `crash.log` dans
le même dossier.

```powershell
# Follow the server log
Get-Content "C:\ProgramData\SolidPing\logs\solidping.log" -Tail 100 -Wait

# Crash output, if any
Get-Content "C:\ProgramData\SolidPing\logs\crash.log"
```

## Mise à jour {#updating}

Arrêtez d'abord le service : Windows ne permet pas de remplacer un `.exe` en cours d'exécution.

Avec winget :

```powershell
solidping service stop
winget upgrade fclairamb.SolidPing
solidping service start
```

Avec un binaire téléchargé, extrayez le nouveau `solidping.exe` par-dessus l'ancien, sur place : le
service pointe vers son chemin absolu.

```powershell
solidping service stop
Invoke-WebRequest -Uri "https://github.com/fclairamb/solidping/releases/latest/download/solidping-windows-amd64.zip" -OutFile "solidping-windows-amd64.zip"
Expand-Archive -Path "solidping-windows-amd64.zip" -DestinationPath "C:\Program Files\SolidPing" -Force
solidping service start
```

Le dossier de données n'est pas touché par une mise à niveau.

## Dépannage {#troubleshooting}

### Le service ne démarre pas {#service-wont-start}

1. Vérifiez `C:\ProgramData\SolidPing\logs\solidping.log` et `crash.log`
2. Vérifiez `C:\ProgramData\SolidPing\config.yml`
3. Assurez-vous que la base de données est accessible
4. Vérifiez que le port 4000 n'est pas utilisé : `netstat -an | findstr :4000`

`solidping service run` est ce que Windows lance ; lancé depuis un terminal, il
refuse de démarrer. Pour déboguer dans une console, arrêtez le service et lancez
`solidping serve` depuis le dossier de données à la place.

### Problèmes de permissions {#permission-issues}

`service install`, `uninstall`, `start` et `stop` nécessitent une invite
administrateur, tout comme la modification de quoi que ce soit dans `C:\ProgramData\SolidPing`.

## Stockage de fichiers {#file-storage}

À côté de la base de données, SolidPing écrit une poignée de blobs — logos
d'organisation, ressources de pages de statut, captures d'écran d'incidents — sous
`SP_FILESTORAGE_LOCAL_ROOT` (défaut `./data/files`, relatif au répertoire de travail). Le service
s'exécute depuis `C:\ProgramData\SolidPing`, de sorte que cela se résout en
`C:\ProgramData\SolidPing\data\files` et il n'y a
rien de plus à configurer ici — cela ne compte que pour les déploiements
conteneurisés. Voir [File Storage](/configuration/file-storage) pour le backend
S3, utile dès que vous exécutez plus d'un nœud.

## Étapes suivantes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Types de contrôles](/features/check-types) - Configurez vos premiers contrôles
