# 주석(Commentary)

* 원문: [Commentary](https://go.dev/doc/effective_go#commentary)
* 번역자: Jeongbu Yoon (@coma333ryu)


Go언어는 C언어 스타일의 `/* */` 블럭주석과 C++스타일의 // 한줄(line) 주석을 제공한다. 한줄주석은 일반적으로 사용되고, 블럭주석은 대부분의 패키지(package)주석에 나타난다. 하지만 표현식 안이나 많은 코드를 주석처리하는데 유용하다.

최상위 선언문 바로 앞에 빈 줄 없이 나타나는 주석은 해당 선언 자체를 문서화하는 것으로 간주된다. 이러한 "문서 주석(doc comments)"은 해당 Go 패키지나 명령의 주요 문서 역할을 한다. 문서 주석에 대한 자세한 내용은 "[Go Doc Comments](https://go.dev/doc/comment)"를 참고하라.
