# Собирает файлы переводов из translations.csv.
#
# Источник правды — сам файл translations.csv в этой папке. Прежняя версия
# скрипта скачивала его из чужой таблицы и затирала местную: узбекский и
# таджикский пропадали при первом же запуске.
#
# Запуск: python3 generate-translations.py

import csv
import json
import os

directory = os.path.dirname(os.path.realpath(__file__))
csv_path = os.path.join(directory, "translations.csv")
output_directory = os.path.join(directory, "generated")

print("Читаю", csv_path)

with open(csv_path, "r", encoding="utf-8") as file:
    rows = list(csv.reader(file))

if len(rows) < 3:
    raise SystemExit("В translations.csv нет строк с переводами")

languages = rows[0][1:]
os.makedirs(output_directory, exist_ok=True)

for index, language in enumerate(languages, start=1):
    if language == "":
        continue

    translations = {}
    for row in rows[2:]:
        # Пустая ячейка означает «перевода нет»: easy_localization возьмёт
        # запасной язык, а пустая строка показалась бы пустым местом в
        # интерфейсе.
        if index >= len(row) or row[index] == "":
            continue
        translations[row[0]] = row[index]

    path = os.path.join(output_directory, language + ".json")
    with open(path, "w", encoding="utf-8") as file:
        json.dump(translations, file, indent=2, ensure_ascii=False)

    print(language, "-", len(translations), "строк")

print("Готово")
