"""Exercise the local dashboard against an isolated CLI/Mihomo instance.

Requires the optional Python Playwright package and its Chromium browser.
Only synthetic loopback proxy endpoints are imported.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument("--mihomo", type=Path, required=True)
    parser.add_argument("--screenshots", type=Path, default=Path(".cache/ui-smoke"))
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(prefix="proxyflow-ui-") as temp:
        data = Path(temp)
        command = [str(args.cli.resolve()), "--dir", temp, "--mihomo", str(args.mihomo.resolve())]
        env = dict(os.environ, PROXYFLOW_PROBE_URL="http://probe.invalid/health")
        subprocess.run(command + ["start"], check=True, capture_output=True, env=env)
        try:
            session = json.loads((data / "supervisor.json").read_text())
            with sync_playwright() as p:
                browser = p.chromium.launch(headless=True)
                try:
                    page = browser.new_page(viewport={"width": 1360, "height": 940})
                    errors = []
                    page.on("pageerror", lambda e: errors.append(str(e)))
                    page.goto("http://" + session["Address"])
                    page.wait_for_load_state("networkidle")
                    page.locator("input[type=file]").set_input_files(str(data / "supervisor.json"))
                    expect(page.get_by_role("button", name="Новый профиль", exact=True)).to_be_visible()
                    page.get_by_role("button", name="Подписки", exact=True).click()
                    page.get_by_label("Имя источника", exact=True).fill("Проверочный импорт")
                    # A compatible sing-box file with an unsupported direct outbound.
                    fixture = data / "profile.json"
                    fixture.write_text(json.dumps({"outbounds": [
                        {"type": "socks", "server": "127.0.0.1", "server_port": 9},
                        {"type": "direct"},
                    ]}), encoding="utf-8")
                    page.locator("input[type=file]").set_input_files(str(fixture))
                    page.get_by_role("button", name="Импортировать", exact=True).click()
                    expect(page.get_by_text("Принято 1", exact=True)).to_be_visible(timeout=20000)
                    expect(page.get_by_text("Не поддерживаются, некорректны или отклонены Mihomo · 1", exact=True)).to_be_visible()
                    page.get_by_role("button", name="Узлы и группы", exact=True).click()
                    page.get_by_role("button", name="Новая группа", exact=True).click()
                    page.get_by_label("Имя", exact=True).fill("Германия GitHub")
                    page.get_by_label("Добавлять по фильтрам").check()
                    page.get_by_label("Страна выхода", exact=True).fill("de")
                    page.get_by_label("Доступность сервиса").select_option("github")
                    page.get_by_label("Скорость от, Мбит/с", exact=True).fill("5")
                    page.get_by_role("button", name="Сохранить", exact=True).click()
                    # Hold the port response to reproduce the save/suggestion race deterministically.
                    pending_ports = []
                    page.route("**/api/free-port", lambda route: pending_ports.append(route))
                    page.get_by_role("button", name="Создать прокси", exact=True).click()
                    expect(page.get_by_label("Имя", exact=True)).to_have_value("Германия GitHub")
                    expect(page.get_by_label("Германия GitHub", exact=True)).to_be_checked()
                    expect(page.get_by_role("button", name="Сохранить", exact=True)).to_be_disabled()
                    expect(page.get_by_label("Порт", exact=True)).to_be_disabled()
                    page.wait_for_timeout(100)
                    assert len(pending_ports) == 1
                    pending_ports.pop().continue_()
                    expect(page.get_by_role("button", name="Сохранить", exact=True)).to_be_enabled()
                    port = page.get_by_label("Порт", exact=True).input_value()
                    page.get_by_role("button", name="Сохранить", exact=True).click()
                    expect(page.get_by_text("Трафик заблокирован: нет подходящего узла", exact=True)).to_be_visible(timeout=15000)
                    expect(page.get_by_role("button", name="127.0.0.1:" + port, exact=True)).to_be_visible()
                    page.screenshot(path=str(args.screenshots / "proxies-desktop.png"), full_page=True)
                    page.reload()
                    page.wait_for_load_state("networkidle")
                    page.locator("input[type=file]").set_input_files(str(data / "supervisor.json"))
                    expect(page.get_by_role("button", name="127.0.0.1:" + port, exact=True)).to_be_visible()
                    page.get_by_role("button", name="Узлы и группы", exact=True).click()
                    page.get_by_role("button", name="Настроить Германия GitHub", exact=True).click()
                    expect(page.get_by_label("Доступность сервиса")).to_have_value("github")
                    expect(page.get_by_label("Страна выхода", exact=True)).to_have_value("DE")
                    page.get_by_role("button", name="Отмена", exact=True).click()
                    page.screenshot(path=str(args.screenshots / "groups-desktop.png"), full_page=True)
                    page.set_viewport_size({"width": 390, "height": 844})
                    page.screenshot(path=str(args.screenshots / "groups-mobile.png"), full_page=True)
                    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Mobile page overflow"
                    assert not errors, errors
                finally:
                    browser.close()
        finally:
            subprocess.run(command + ["stop"], check=True, capture_output=True, env=env)
    print("PASS: file import, partial rejection, service category, proxy port, persistence, no-route state, mobile layout")


if __name__ == "__main__":
    main()
