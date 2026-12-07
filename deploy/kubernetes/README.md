# Kubernetes example

1. Create the Secret. Every value below is an environment variable from
   [`.env.example`](../../.env.example); add only the channels you use.

   ```bash
   kubectl create namespace otpgate
   kubectl -n otpgate create secret generic otpgate-secrets \
     --from-literal=DATABASE_URL='postgres://otpgate:…@postgres:5432/otpgate?sslmode=disable' \
     --from-literal=API_KEYS="$(openssl rand -hex 32)" \
     --from-literal=CODE_PEPPER="$(openssl rand -hex 32)" \
     --from-literal=TELEGRAM_GATEWAY_TOKEN='…' \
     --from-literal=WHATSAPP_TOKEN='…' --from-literal=WHATSAPP_PHONE_NUMBER_ID='…' --from-literal=WHATSAPP_TEMPLATE='…'
   ```

   ⚠️ Keep `CODE_PEPPER` safe and stable. Changing it makes every code already
   sent fail to verify.

2. Migrate, then deploy:

   ```bash
   kubectl apply -f migrate-job.yaml && kubectl -n otpgate wait --for=condition=complete job/otpgate-migrate
   kubectl apply -f otpgate.yaml
   ```

3. Call it from your backend at `http://otpgate.otpgate.svc:8080`.
