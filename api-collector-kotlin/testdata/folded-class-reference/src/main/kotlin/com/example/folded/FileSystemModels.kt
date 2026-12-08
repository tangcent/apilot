package com.example.folded

data class DirectoryRequestDto(
  val path: String = "",
  val showFiles: Boolean = false,
)

data class DirectoryListingDto(
  val parent: String? = null,
  val directories: List<String> = listOf(),
)
