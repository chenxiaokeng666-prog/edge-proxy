/* Loaded into wrk with LD_PRELOAD. wrk measures requests with gettimeofday, the
 * clock that the system may set back. Docker Desktop does so by a few
 * milliseconds about twice a minute. A request that ends right after that gets a
 * negative duration, which wrk counts as a timeout. */
#include <sys/time.h>
#include <time.h>

int gettimeofday(struct timeval *restrict tv, void *restrict tz) {
  struct timespec now;
  (void)tz;
  if (clock_gettime(CLOCK_MONOTONIC, &now) != 0) return -1;
  tv->tv_sec = now.tv_sec;
  tv->tv_usec = now.tv_nsec / 1000;
  return 0;
}
