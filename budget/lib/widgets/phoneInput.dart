import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show FilteringTextInputFormatter;
import 'package:hamyon/widgets/textInput.dart';

// Код страны не спрашиваем: он один и тот же у всех, кто здесь работает.
// Человек вводит девять своих цифр, и больше поле ничего не принимает — ни
// букв, ни плюса, ни пробелов.
//
// Так номер не разъедется между регистрацией и входом. Логин на сервере
// уникален, и один и тот же номер, записанный при регистрации как
// «+992 90 123 45 67», а при входе как «901234567», сделал бы из одного
// человека двух — второго, которого не существует, и вход давал бы «неверный
// логин или пароль» при верном пароле.
const String phoneCountryCode = "+992";
const String phoneCountryDigits = "992";
const int phoneLocalDigits = 9;

class PhoneInput extends StatelessWidget {
  const PhoneInput({
    required this.onChanged,
    this.initialValue,
    this.autoFocus = false,
    super.key,
  });

  // Отдаёт номер целиком, в том виде, в котором его хранит сервер.
  final void Function(String) onChanged;
  final String? initialValue;
  final bool autoFocus;

  @override
  Widget build(BuildContext context) {
    return TextInput(
      labelText: "phone-number".tr(),
      initialValue: initialValue,
      autoFocus: autoFocus,
      prefix: phoneCountryCode + " ",
      keyboardType: TextInputType.phone,
      maxLength: phoneLocalDigits,
      inputFormatters: [FilteringTextInputFormatter.digitsOnly],
      onChanged: (typed) => onChanged(fullPhoneNumber(typed)),
      icon: Icons.phone_outlined,
    );
  }
}

// Полный номер: то, что человек набрал, вместе с кодом страны. Пустое поле
// остаётся пустым — иначе один код страны уехал бы на сервер как логин.
String fullPhoneNumber(String localDigits) {
  final String digits = localDigits.trim();
  if (digits.isEmpty) return "";
  return phoneCountryDigits + digits;
}
