import struct
import tempfile
import unittest
from pathlib import Path
import wave

import numpy as np

import latency


class LatencyTests(unittest.TestCase):
    rate = 8000

    def fixture(self, directory, delay_ms=0, *, invert=False, drop=False, drift=0):
        rng = np.random.default_rng(41)
        reference = np.convolve(rng.standard_normal(self.rate * 12), [0.2, 0.6, 0.2], mode="same") * 0.06
        positions = np.arange(len(reference), dtype=float)
        receiver = np.interp(positions * (1 - drift) - delay_ms * self.rate / 1000,
                             positions, reference, left=0, right=0)
        receiver = receiver * (-0.45 if invert else 0.45) + rng.normal(0, 0.0002, len(reference))
        if drop:
            receiver[self.rate * 5:self.rate * 7] = 0
        path = Path(directory) / "recording.wav"
        with wave.open(str(path), "wb") as wav:
            wav.setnchannels(2); wav.setsampwidth(2); wav.setframerate(self.rate)
            pcm = np.rint(np.column_stack((reference, receiver)) * 32767).astype("<i2")
            wav.writeframes(pcm.tobytes())
        return path

    def test_known_positive_negative_zero_offsets_and_polarity(self):
        for offset in (0, 43.25, 850, -410):
            with self.subTest(offset=offset), tempfile.TemporaryDirectory() as directory:
                result = latency.analyze(self.fixture(directory, offset, invert=True))
                self.assertEqual("usable", result["analysis_status"])
                self.assertAlmostEqual(offset, result["summary"]["median_ms"], delta=0.125)
                self.assertTrue(all(o["polarity"] == -1 for o in result["observations"]))
                self.assertIsNone(result["uncertainty_ms"])

    def test_fixture_skew_is_subtracted_and_settings_preserved(self):
        with tempfile.TemporaryDirectory() as directory:
            result = latency.analyze(self.fixture(directory, 125), channel_skew_ms=3, uncertainty_ms=1.5)
            self.assertAlmostEqual(122, result["summary"]["median_ms"], delta=0.125)
            self.assertEqual(1.5, result["uncertainty_ms"])
            self.assertEqual(3, result["settings"]["channel_skew_ms"])

    def test_bad_windows_are_reported_instead_of_biasing_percentiles(self):
        with tempfile.TemporaryDirectory() as directory:
            result = latency.analyze(self.fixture(directory, 100, drop=True))
            self.assertEqual("needs_review", result["analysis_status"])
            self.assertLess(result["windows_accepted"], result["windows_total"])
            self.assertAlmostEqual(100, result["summary"]["median_ms"], delta=0.125)

    def test_unit_threshold_accepts_exact_pcm_gain_offset_and_polarity_only(self):
        margin, size, delay = 96, 800, 38
        for seed in range(4):
            samples = np.random.default_rng(seed).integers(-31500, 31500, size + 2 * margin)
            for gain, offset in ((1, 0), (-1, 0), (0.5, 127)):
                with self.subTest(seed=seed, gain=gain):
                    # Stay on the PCM16 grid even when halving the gain.
                    source = samples if gain != 0.5 else samples // 2 * 2
                    reference = source[margin:margin + size] / 32768
                    search = (np.roll(source, delay) * gain + offset) / 32768
                    result = latency.estimate(reference, search, self.rate, margin, min_correlation=1)
                    self.assertEqual("accepted", result["status"])
                    self.assertEqual(delay, result["lag_samples"])
                    self.assertEqual(1 if gain > 0 else -1, result["polarity"])
                    self.assertEqual(1.0, result["correlation"])
                    search[margin + delay + 1] += 1 / 32768
                    self.assertEqual("weak_match", latency.estimate(
                        reference, search, self.rate, margin, min_correlation=1)["status"])

    def test_unit_threshold_does_not_round_a_one_count_error_up_to_perfect(self):
        rate, margin = 96000, 960
        search = np.random.default_rng(0).choice([-32700, 32700], rate + 2 * margin) / 32768
        reference = search[margin:-margin].copy()
        search[margin + 10] += 1 / 32768
        result = latency.estimate(reference, search, rate, margin, min_correlation=1)
        self.assertEqual("weak_match", result["status"])
        self.assertLess(result["correlation"], 1)
        self.assertEqual("accepted", latency.estimate(reference, search, rate, margin)["status"])

    def test_silence_periodic_tones_and_clipping_are_not_confident_delays(self):
        length, margin = 800, 400
        zero = latency.estimate(np.zeros(length), np.zeros(length + 2 * margin), self.rate, margin)
        self.assertEqual("reference_silent", zero["status"])
        tone = np.sin(np.arange(length + 2 * margin) * 2 * np.pi * 400 / self.rate) * 0.03
        repeated = latency.estimate(tone[margin:margin + length], tone, self.rate, margin)
        self.assertEqual("ambiguous", repeated["status"])
        clipped = np.sign(np.random.default_rng(3).standard_normal(length + 2 * margin))
        result = latency.estimate(clipped[margin:margin + length], clipped, self.rate, margin)
        self.assertEqual("clipping", result["status"])

    def test_delay_at_search_boundary_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            result = latency.analyze(self.fixture(directory, 100), max_lag_ms=100)
            self.assertEqual(0, result["windows_accepted"])
            self.assertIsNone(result["summary"])

    def test_gradual_drift_remains_visible(self):
        with tempfile.TemporaryDirectory() as directory:
            result = latency.analyze(self.fixture(directory, 120, drift=0.0001))
            self.assertEqual("usable", result["analysis_status"])
            self.assertAlmostEqual(6, result["summary"]["lag_slope_ms_per_minute"], delta=1)

    def test_probe_is_repeatable_quiet_and_exclusive(self):
        first = latency.probe(5, 48000, 12)
        self.assertTrue(np.array_equal(first, latency.probe(5, 48000, 12)))
        self.assertFalse(np.array_equal(first, latency.probe(5, 48000, 13)))
        self.assertLessEqual(np.max(np.abs(first)), 0.03000001)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "probe.wav"
            result = latency.write_probe(path, 5, 48000, 12)
            self.assertEqual(latency.sha256(path), result["sha256"])
            with self.assertRaises(FileExistsError):
                latency.write_probe(path, 5, 48000, 12)

    def test_missing_audio_after_the_last_search_window_is_not_usable(self):
        with tempfile.TemporaryDirectory() as directory:
            path = self.fixture(directory, 125)
            original = path.read_bytes()
            # A 12 s recording has 0.7 s left after the final default search.
            # Preserve the data chunk's declared length, even if RIFF was resized.
            for missing in (1, 4, self.rate * 2):
                for resize_riff in (False, True):
                    with self.subTest(missing=missing, resize_riff=resize_riff):
                        data = bytearray(original[:-missing])
                        if resize_riff:
                            struct.pack_into("<I", data, 4, len(data) - 8)
                        path.write_bytes(data)
                        with self.assertRaisesRegex(ValueError, "Truncated recording"):
                            latency.analyze(path)

    def test_partial_pcm_frame_is_rejected_but_trailing_chunks_are_allowed(self):
        with tempfile.TemporaryDirectory() as directory:
            path = self.fixture(directory, 125)
            data = bytearray(path.read_bytes())
            data.extend(b"JUNK" + struct.pack("<I", 4) + b"test")
            struct.pack_into("<I", data, 4, len(data) - 8)
            path.write_bytes(data)
            self.assertEqual("usable", latency.analyze(path)["analysis_status"])
            # Count the first two bytes of JUNK as audio, leaving half a stereo frame.
            size = data.index(b"data") + 4
            struct.pack_into("<I", data, size, struct.unpack_from("<I", data, size)[0] + 2)
            path.write_bytes(data)
            with self.assertRaisesRegex(ValueError, "Incomplete PCM frame"):
                latency.analyze(path)

    def test_declared_partial_frame_is_invalid_even_when_its_bytes_are_missing(self):
        with tempfile.TemporaryDirectory() as directory:
            path = self.fixture(directory, 125)
            data = bytearray(path.read_bytes())
            # Odd, padded metadata before the real data header includes a decoy.
            prefix = b"JUNK" + struct.pack("<I", 9) + b"data" + struct.pack("<I", 1) + b"x\x00"
            pos = data.index(b"data")
            data[pos:pos] = prefix
            size = pos + len(prefix) + 4
            length = struct.unpack_from("<I", data, size)[0]
            struct.pack_into("<I", data, 4, len(data) - 8)
            path.write_bytes(data)
            self.assertEqual("usable", latency.analyze(path)["analysis_status"])
            for extra in (1, 2, 3):
                for extend_riff in (False, True):
                    with self.subTest(extra=extra, extend_riff=extend_riff):
                        struct.pack_into("<I", data, size, length + extra)
                        struct.pack_into("<I", data, 4, len(data) - 8 + (extra if extend_riff else 0))
                        path.write_bytes(data)
                        with self.assertRaisesRegex(ValueError, "Incomplete PCM frame"):
                            latency.analyze(path)

    def test_invalid_channels_and_nonfinite_settings_fail(self):
        with tempfile.TemporaryDirectory() as directory:
            path = self.fixture(directory)
            for settings in ({"reference_channel": 2}, {"receiver_channel": 3}, {"max_lag_ms": float("nan")},
                             {"uncertainty_ms": -1}, {"step_ms": 10}):
                with self.subTest(settings=settings), self.assertRaises(ValueError):
                    latency.analyze(path, **settings)


if __name__ == "__main__":
    unittest.main()
