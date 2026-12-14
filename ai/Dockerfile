FROM python:3.12-slim
WORKDIR /app
ENV HF_HOME=/models/huggingface \
    AI_DEVICE=cpu
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
COPY certs/russian_trusted_root_ca_pem.crt /usr/local/share/ca-certificates/russian-trusted-root-ca.crt
COPY certs/russian_trusted_sub_ca_pem.crt /usr/local/share/ca-certificates/russian-trusted-sub-ca.crt
RUN update-ca-certificates
COPY app ./app
EXPOSE 8000
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
