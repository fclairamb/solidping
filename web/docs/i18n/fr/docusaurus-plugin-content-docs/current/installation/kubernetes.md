---
sidebar_position: 3
title: Kubernetes
---

# Déploiement Kubernetes

SolidPing peut être déployé sur Kubernetes pour la haute disponibilité et la scalabilité.

## Prérequis {#prerequisites}

- Cluster Kubernetes (1.20+)
- kubectl configuré
- Base de données PostgreSQL (managée ou auto-hébergée)

## Déploiement de base {#basic-deployment}

### Namespace et Secret {#namespace-and-secret}

```yaml
# namespace.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: solidping
---
# secret.yaml
apiVersion: v1
kind: Secret
metadata:
  name: solidping-secrets
  namespace: solidping
type: Opaque
stringData:
  db-url: "postgresql://user:password@postgres-host:5432/solidping?sslmode=require"
```

### Deployment {#deployment}

```yaml
# deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: solidping
  namespace: solidping
  labels:
    app: solidping
spec:
  replicas: 2
  selector:
    matchLabels:
      app: solidping
  template:
    metadata:
      labels:
        app: solidping
    spec:
      containers:
        - name: solidping
          image: ghcr.io/fclairamb/solidping:latest
          ports:
            - containerPort: 4000
          env:
            - name: SP_DB_TYPE
              value: "postgres"
            - name: SP_DB_URL
              valueFrom:
                secretKeyRef:
                  name: solidping-secrets
                  key: db-url
            - name: SP_SERVER_LISTEN
              value: ":4000"
          resources:
            requests:
              memory: "128Mi"
              cpu: "100m"
            limits:
              memory: "512Mi"
              cpu: "500m"
          livenessProbe:
            httpGet:
              path: /api/mgmt/health
              port: 4000
            initialDelaySeconds: 10
            periodSeconds: 30
          readinessProbe:
            httpGet:
              path: /api/mgmt/health
              port: 4000
            initialDelaySeconds: 5
            periodSeconds: 10
```

### Service {#service}

```yaml
# service.yaml
apiVersion: v1
kind: Service
metadata:
  name: solidping
  namespace: solidping
spec:
  selector:
    app: solidping
  ports:
    - protocol: TCP
      port: 80
      targetPort: 4000
  type: ClusterIP
```

### Ingress {#ingress}

```yaml
# ingress.yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: solidping
  namespace: solidping
  annotations:
    kubernetes.io/ingress.class: nginx
    cert-manager.io/cluster-issuer: letsencrypt-prod
spec:
  tls:
    - hosts:
        - monitoring.example.com
      secretName: solidping-tls
  rules:
    - host: monitoring.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: solidping
                port:
                  number: 80
```

## Appliquer la configuration {#apply-configuration}

```bash
kubectl apply -f namespace.yaml
kubectl apply -f secret.yaml
kubectl apply -f deployment.yaml
kubectl apply -f service.yaml
kubectl apply -f ingress.yaml
```

SolidPing compresse ses propres réponses en gzip (`SP_SERVER_COMPRESSION`, défaut
`true`), si bien que l'ingress n'a pas besoin d'une annotation de compression propre —
et en activer une de toute façon est inoffensif, puisqu'une réponse qui porte déjà
`Content-Encoding` passe sans être touchée.

## Stockage de fichiers {#file-storage}

SolidPing écrit une poignée de blobs hors de la base de données — logos d'organisation,
ressources de pages de statut, captures d'écran d'incidents. Par défaut
(`SP_FILESTORAGE_TYPE=local`) ils atterrissent à `SP_FILESTORAGE_LOCAL_ROOT`
(défaut `./data/files`), relatif au répertoire de travail du conteneur. **Tant que ce
chemin n'est pas adossé à un volume monté, chaque téléversement est détruit à la
prochaine recréation du pod** — un rollout, une replanification, quoi que ce soit — et
l'échec est silencieux : rien ne plante à l'écriture, seulement à une lecture
ultérieure. Voir [Stockage de fichiers](/configuration/file-storage) pour le guide complet.

### Option A — PersistentVolumeClaim (réplique unique) {#option-a--persistentvolumeclaim-single-replica}

Ajoutez un PVC et montez-le sur un chemin absolu, pour que
`SP_FILESTORAGE_LOCAL_ROOT` n'ait aucune ambiguïté de répertoire de travail :

```yaml
# solidping-files-pvc.yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: solidping-files
  namespace: solidping
spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 5Gi
```

```yaml
    spec:
      containers:
        - name: solidping
          image: ghcr.io/fclairamb/solidping:latest
          env:
            - name: SP_FILESTORAGE_LOCAL_ROOT
              value: "/data/files"
          volumeMounts:
            - name: files
              mountPath: /data/files
      volumes:
        - name: files
          persistentVolumeClaim:
            claimName: solidping-files
```

:::caution ReadWriteOnce vous plafonne à une réplique
Un PVC `ReadWriteOnce` ne peut être monté que par des pods planifiés sur un seul
nœud, si bien qu'un `Deployment` qui l'utilise ne peut pas scaler au-delà de
`replicas: 1` — le `Deployment` d'exemple ci-dessus tourne avec `replicas: 2`, ce
avec quoi cette option est incompatible. Redescendez à une seule réplique, ou
utilisez le backend S3 ci-dessous si vous en voulez plusieurs.
:::

### Option B — backend S3 (multi-répliques) {#option-b--s3-backend-multi-replica}

Le backend S3 ne garde aucun état local, si bien qu'il fonctionne avec n'importe quel
nombre de répliques :

```yaml
          env:
            - name: SP_FILESTORAGE_TYPE
              value: "s3"
            - name: SP_FILESTORAGE_S3_BUCKET
              value: "solidping"
            - name: SP_FILESTORAGE_S3_REGION
              value: "us-east-1"
            - name: SP_FILESTORAGE_S3_ACCESS_KEY
              valueFrom:
                secretKeyRef:
                  name: solidping-secrets
                  key: s3-access-key
            - name: SP_FILESTORAGE_S3_SECRET_KEY
              valueFrom:
                secretKeyRef:
                  name: solidping-secrets
                  key: s3-secret-key
```

Voir [Stockage de fichiers](/configuration/file-storage) pour les réglages
d'endpoint/path-style dont un magasin compatible S3 non-AWS a besoin, et la référence
complète des variables.

## Avec Helm {#with-helm}

Le chart est publié à chaque release :

```bash
helm install solidping oci://ghcr.io/fclairamb/charts/solidping \
  --set baseUrl=https://status.example.com
```

Il tourne sur SQLite par défaut. Pour tourner sur PostgreSQL via un cluster
[CloudNativePG](https://cloudnative-pg.io) créé par le chart
(l'opérateur CNPG doit être installé) :

```bash
helm install solidping oci://ghcr.io/fclairamb/charts/solidping \
  --set baseUrl=https://status.example.com \
  --set database.cnpg.enabled=true
```

Pour utiliser un PostgreSQL existant à la place, mettez sa chaîne de connexion dans un
Secret sous la clé `url` et définissez `database.type=postgres` et
`database.existingSecret=<nom du secret>`. Toutes les valeurs sont dans le
[`values.yaml`](https://github.com/solidping/solidping/blob/main/deploy/helm/solidping/values.yaml)
du chart.

### Chiffrement {#encryption}

Le chart chiffre les secrets stockés d'emblée : avec les valeurs par défaut, le
serveur génère sa clé maître dans `/data/encryption.key` au premier démarrage,
sur le volume persistant, si bien qu'une sauvegarde de la base seule ne révèle
aucun secret. Sauvegardez ce fichier de clé séparément de la base — le perdre
fait perdre tous les secrets chiffrés. La clé se trouve avec la base sur le même
volume, elle ne protège donc pas contre le vol du volume lui-même.

Pour gérer la clé vous-même, mettez une clé de 32 octets encodée en base64 dans
un Secret et définissez `encryption.existingSecret` :

```bash
kubectl create secret generic solidping-encryption \
  --from-literal=master-key="$(openssl rand -base64 32)"
helm install solidping oci://ghcr.io/fclairamb/charts/solidping \
  --set baseUrl=https://status.example.com \
  --set encryption.existingSecret=solidping-encryption
```

Le chart la transmet au pod sous la forme de `SP_ENCRYPTION_MASTER_KEY` (sous la
clé `encryption.existingSecretKey`, `master-key` par défaut), qui l'emporte sur
le fichier généré. Comme un volume non persistant perdrait une clé générée dès le
premier redémarrage du pod, `persistence.enabled=false` exige
`encryption.existingSecret` — le chart refuse de se rendre sans. Voir
[Sécurité et chiffrement](/configuration/security).

## PostgreSQL sur Kubernetes {#postgresql-on-kubernetes}

Si vous avez besoin de PostgreSQL sur le même cluster :

```yaml
# postgres.yaml
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: postgres
  namespace: solidping
spec:
  serviceName: postgres
  replicas: 1
  selector:
    matchLabels:
      app: postgres
  template:
    metadata:
      labels:
        app: postgres
    spec:
      containers:
        - name: postgres
          image: postgres:16-alpine
          ports:
            - containerPort: 5432
          env:
            - name: POSTGRES_USER
              value: solidping
            - name: POSTGRES_PASSWORD
              valueFrom:
                secretKeyRef:
                  name: solidping-secrets
                  key: postgres-password
            - name: POSTGRES_DB
              value: solidping
          volumeMounts:
            - name: postgres-data
              mountPath: /var/lib/postgresql/data
  volumeClaimTemplates:
    - metadata:
        name: postgres-data
      spec:
        accessModes: ["ReadWriteOnce"]
        resources:
          requests:
            storage: 10Gi
---
apiVersion: v1
kind: Service
metadata:
  name: postgres
  namespace: solidping
spec:
  selector:
    app: postgres
  ports:
    - port: 5432
  clusterIP: None
```

## Workers distribués {#distributed-workers}

Pour déployer des workers dans différentes régions, créez des deployments séparés avec une
configuration propre à chaque région :

```yaml
# worker-us-east.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: solidping-worker-us-east
  namespace: solidping
spec:
  replicas: 1
  selector:
    matchLabels:
      app: solidping-worker
      region: us-east
  template:
    metadata:
      labels:
        app: solidping-worker
        region: us-east
    spec:
      containers:
        - name: solidping
          image: ghcr.io/fclairamb/solidping:latest
          env:
            - name: SP_REGION
              value: "us-east-1"
            # ... other environment variables
```

## Contrôles navigateur (sidecar Chrome headless) {#browser-checks-headless-chrome-sidecar}

L'image SolidPing est distroless et n'embarque aucun navigateur. Pour exécuter des
[contrôles navigateur](/features/check-types#browser), ajoutez un **sidecar** Chrome
headless **à chaque Deployment de checks-worker** et parlez-lui via localhost :

```yaml
    spec:
      containers:
        - name: solidping
          image: ghcr.io/fclairamb/solidping:latest
          env:
            - name: SP_CHECKERS_BROWSER_CDP_URL
              value: "ws://127.0.0.1:9222"
        - name: browser
          image: chromedp/headless-shell:160.0.8195.45
          args:
            # The pod's localhost only: the worker shares it, nothing else needs it.
            - --remote-debugging-address=127.0.0.1
            - --remote-debugging-port=9222
            # Required from Chrome 111 on for a non-browser websocket client.
            - --remote-allow-origins=*
            # Required: no WebRTC UDP around SolidPing's egress proxy. headless-shell reads the
            # "force-" spelling, a desktop Chrome image the other one.
            - --force-webrtc-ip-handling-policy=disable_non_proxied_udp
            - --webrtc-ip-handling-policy=disable_non_proxied_udp
            - --disable-gpu
            - --no-sandbox
          volumeMounts:
            # Chrome mounts /dev/shm; the container default is far too small.
            - name: dshm
              mountPath: /dev/shm
          resources:
            requests: { memory: "512Mi" }
            limits: { memory: "2Gi" }
      volumes:
        - name: dshm
          emptyDir:
            medium: Memory
            sizeLimit: 1Gi
```

Un sidecar plutôt qu'un Deployment de navigateur partagé : le point de terminaison CDP
reste sur localhost (jamais exposé comme Service — un point de terminaison CDP joignable
est le contrôle à distance d'un navigateur), et le cycle de vie du navigateur est couplé au
worker qui l'utilise. Épinglez le tag de l'image pour que chaque région tourne la même
version de Chrome.

Partager le localhost du pod permet aussi au worker de router le trafic du navigateur à
travers son proxy d'egress gardé quand la [politique d'egress](/configuration/egress-policy#browser-checks)
est appliquée : chaque connexion qu'une page établit, WebSockets compris, est alors
refusée avant d'atteindre une adresse privée. Gardez `SP_CHECKERS_BROWSER_CDP_URL` sur
`127.0.0.1` pour cela.

Chaque worker se plafonne à 4 exécutions de navigateur simultanées, dimensionnez donc le
sidecar pour quatre onglets. Les workers qui atteignent leur sidecar annoncent une
capacité `browser` par région ; si le sidecar meurt, les contrôles rapportent une
**erreur** (pas un « down ») et la région cesse d'annoncer la capacité au prochain
heartbeat.

## Surveillance {#monitoring}

SolidPing expose des métriques scrapables par Prometheus, gardées derrière un bearer token
(`SP_METRICS_SCRAPE_TOKEN` — voir
[Observabilité](/features/observability#prometheus-metrics)). Stockez le token dans un
`Secret` et référencé depuis le `ServiceMonitor` plutôt que de l'inliner :

```yaml
# servicemonitor.yaml
apiVersion: v1
kind: Secret
metadata:
  name: solidping-metrics-token
  namespace: solidping
stringData:
  token: <token>
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: solidping
  namespace: solidping
spec:
  selector:
    matchLabels:
      app: solidping
  endpoints:
    - port: http
      path: /metrics
      authorization:
        credentials:
          name: solidping-metrics-token
          key: token
```

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs S3 pour les blobs téléversés
- [Types de contrôles](/features/check-types) - Configurez vos premiers contrôles
