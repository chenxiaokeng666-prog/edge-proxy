FROM alpine:3.20
RUN apk add --no-cache python3 wrk
WORKDIR /benchmark
COPY scripts/benchmark/run.py scripts/benchmark/wrk_report.lua ./
ENTRYPOINT ["python3", "run.py"]
