FROM alpine:3.20 AS clock
RUN apk add --no-cache gcc musl-dev
COPY scripts/benchmark/steady_clock.c .
RUN gcc -Wall -Wextra -shared -fPIC -O2 -o /steady_clock.so steady_clock.c

FROM alpine:3.20
RUN apk add --no-cache python3 wrk
COPY --from=clock /steady_clock.so /usr/local/lib/
# Found before /usr/bin/wrk, so run.py starts wrk with the steady clock.
RUN printf '#!/bin/sh\nLD_PRELOAD=/usr/local/lib/steady_clock.so exec /usr/bin/wrk "$@"\n' > /usr/local/bin/wrk \
  && chmod +x /usr/local/bin/wrk
WORKDIR /benchmark
COPY scripts/benchmark/run.py scripts/benchmark/wrk_report.lua ./
ENTRYPOINT ["python3", "run.py"]
