use std::time::Duration;

// Mirror recovery/timer.go at nanosecond precision. Timer is per connection.
#[derive(Default)]
pub(crate) struct Timer {
    mean: u64,
    deviation: u64,
}
impl Timer {
    pub fn observe(&mut self, d: Duration) {
        if d.is_zero() || d > Duration::from_secs(60) {
            return;
        }
        let n = d.as_nanos() as u64;
        if self.mean == 0 {
            self.mean = n;
            self.deviation = n / 2;
        } else {
            self.deviation = (3 * self.deviation + self.mean.abs_diff(n)) / 4;
            self.mean = (7 * self.mean + n) / 8;
        }
    }
    pub fn rtt(&self) -> Duration {
        Duration::from_nanos(self.mean)
    }
    pub fn plan(&self) -> [Duration; 3] {
        let n = if self.mean == 0 {
            100_000_000
        } else {
            25_000_000.max(self.mean + (self.mean / 4).max(2 * self.deviation))
        };
        [n, n, n + n / 4].map(Duration::from_nanos)
    }
}
#[test]
fn schedule() {
    let mut t = Timer::default();
    assert_eq!(t.plan()[0], Duration::from_millis(100));
    for _ in 0..30 {
        t.observe(Duration::from_millis(20));
    }
    assert_eq!(t.plan()[0], Duration::from_micros(25000));
    t.observe(Duration::from_millis(60));
    assert_eq!(t.rtt(), Duration::from_millis(25));
    assert!(t.plan()[0] >= Duration::from_millis(45));
    for _ in 0..60 {
        t.observe(Duration::from_millis(1));
    }
    assert_eq!(t.plan(), [25000, 25000, 31250].map(Duration::from_micros));
}
